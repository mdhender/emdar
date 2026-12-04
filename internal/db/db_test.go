package db_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mdhender/emdar/internal/cerrs"
	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/engine/behaviour"
	"github.com/mdhender/emdar/internal/model"
)

const repoRoot = "../.."

func TestCreateAndOpenPersistent(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()

	// Opening before create fails with ErrNotExist.
	if _, err := db.Open(dir); !errors.Is(err, cerrs.ErrNotExist) {
		t.Fatalf("Open missing db: got %v, want ErrNotExist", err)
	}

	d, err := db.Create(dir)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	ver, err := d.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if ver != "1" {
		t.Fatalf("SchemaVersion = %q, want 1", ver)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Creating again fails with ErrExists.
	if _, err := db.Create(dir); !errors.Is(err, cerrs.ErrExists) {
		t.Fatalf("Create duplicate: got %v, want ErrExists", err)
	}

	// Re-opening succeeds.
	d2, err := db.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer d2.Close()

	// Non-emdar file is rejected.
	badDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(badDir, db.DatabaseName), []byte("not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Open(badDir); err == nil {
		t.Fatal("Open non-emdar file: expected error, got nil")
	}
}

func TestMultiGameTemporalLifecycle(t *testing.T) {
	ctx := t.Context()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	g1, err := d.CreateGame(ctx, "Alpha", "first game", 1111)
	if err != nil {
		t.Fatal(err)
	}
	g2, err := d.CreateGame(ctx, "Beta", "second game", 2222)
	if err != nil {
		t.Fatal(err)
	}

	// Duplicate active name is rejected.
	if _, err := d.CreateGame(ctx, "alpha", "dup", 3333); !errors.Is(err, cerrs.ErrExists) {
		t.Fatalf("duplicate name: got %v, want ErrExists", err)
	}

	// ResolveGame works by ID and by name.
	if resolved, err := d.ResolveGame(ctx, "beta"); err != nil || resolved.ID != g2.ID {
		t.Fatalf("ResolveGame(beta): got %v, %v", resolved, err)
	}

	cfgs, err := behaviour.Species(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	setupOne := func(g *db.Game) {
		t.Helper()
		for i := range cfgs {
			if _, err := d.EnsureSpecies(ctx, g.ID, i+1); err != nil {
				t.Fatal(err)
			}
		}
		eng := engine.New(d.WorldStore(g.ID, 0), g.Name).WithSeed(g.Seed)
		if _, err := eng.CreateGalaxy(ctx, engine.GalaxyOptions{Species: behaviour.GalaxySpecies}); err != nil {
			t.Fatal(err)
		}
		if err := eng.CreateHomeSystemTemplates(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := eng.CreateSpecies(ctx, cfgs, behaviour.SpeciesRadius); err != nil {
			t.Fatal(err)
		}
		if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
			t.Fatal(err)
		}
	}

	setupOne(g1)
	setupOne(g2)

	// Writing to released turn 0 must fail with ErrTurnReleased.
	w0, err := d.WorldStore(g1.ID, 0).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.WorldStore(g1.ID, 0).IngestWorld(ctx, "", w0); !errors.Is(err, db.ErrTurnReleased) {
		t.Fatalf("write released turn 0: got %v, want ErrTurnReleased", err)
	}

	// Run turn 1 for Alpha, then discard it and verify turn 1 falls back to turn 0 state.
	runTurn := func(g *db.Game, turnNo int) {
		t.Helper()
		ws := d.WorldStore(g.ID, turnNo)
		eng := engine.New(ws, g.Name).WithSeed(g.Seed)
		ords, err := eng.CreateOrders(ctx, nil, func(int) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		for spNo, body := range ords {
			if _, err := d.SubmitOrders(ctx, g.ID, turnNo, spNo, body); err != nil {
				t.Fatal(err)
			}
		}
		stored, err := d.LatestOrders(ctx, g.ID, turnNo)
		if err != nil {
			t.Fatal(err)
		}
		for _, phase := range engine.PhaseNames() {
			if err := eng.RunPhase(ctx, phase, engine.Orders(stored)); err != nil {
				t.Fatalf("%s t%d %s: %v", g.Name, turnNo, phase, err)
			}
		}
	}

	runTurn(g1, 1)
	w1Cand, err := d.WorldStore(g1.ID, 1).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if w1Cand.Galaxy.TurnNumber != 1 {
		t.Fatalf("Alpha turn 1 candidate TurnNumber = %d, want 1", w1Cand.Galaxy.TurnNumber)
	}

	if err := d.DiscardTurn(ctx, g1.ID, 1); err != nil {
		t.Fatal(err)
	}
	w1AfterDiscard, err := d.WorldStore(g1.ID, 1).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if w1AfterDiscard.Galaxy.TurnNumber != 0 {
		t.Fatalf("Alpha turn 1 after discard TurnNumber = %d, want 0", w1AfterDiscard.Galaxy.TurnNumber)
	}

	// Re-run and release turn 1 for Alpha, and turn 1 + 2 for Beta.
	runTurn(g1, 1)
	if err := d.SaveReport(ctx, g1.ID, 1, 1, []byte("alpha turn 1 report")); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g1.ID, 1); err != nil {
		t.Fatal(err)
	}

	runTurn(g2, 1)
	if err := d.ReleaseTurn(ctx, g2.ID, 1); err != nil {
		t.Fatal(err)
	}
	runTurn(g2, 2)
	if err := d.ReleaseTurn(ctx, g2.ID, 2); err != nil {
		t.Fatal(err)
	}

	// Historical as-of reads remain intact and independent per game.
	g1t0, err := d.WorldStore(g1.ID, 0).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g1t1, err := d.WorldStore(g1.ID, 1).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	g2t2, err := d.WorldStore(g2.ID, 2).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if g1t0.Galaxy.TurnNumber != 0 || g1t1.Galaxy.TurnNumber != 1 || g2t2.Galaxy.TurnNumber != 2 {
		t.Fatalf("as-of turn numbers: g1t0=%d g1t1=%d g2t2=%d",
			g1t0.Galaxy.TurnNumber, g1t1.Galaxy.TurnNumber, g2t2.Galaxy.TurnNumber)
	}

	rpt, err := d.Report(ctx, g1.ID, 1, 1)
	if err != nil || string(rpt) != "alpha turn 1 report" {
		t.Fatalf("Report: got %q, %v", rpt, err)
	}

	// Soft-delete and hard-remove Beta without affecting Alpha.
	if err := d.DeleteGame(ctx, g2.ID); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoveGame(ctx, g2.ID); err != nil {
		t.Fatal(err)
	}
	games, err := d.Games(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 1 || games[0].ID != g1.ID {
		t.Fatalf("remaining games: got %d, want only Alpha", len(games))
	}
}

// TestScannedTurnFromKnowledgeEvents checks that the turn a species last
// scanned a system comes from its scan events, as of each turn.
func TestScannedTurnFromKnowledgeEvents(t *testing.T) {
	ctx := t.Context()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	g, err := d.CreateGame(ctx, "scangame", "ScanGame", 77)
	if err != nil {
		t.Fatal(err)
	}
	cfgs, err := behaviour.Species(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfgs {
		if _, err := d.EnsureSpecies(ctx, g.ID, i+1); err != nil {
			t.Fatal(err)
		}
	}
	eng := engine.New(d.WorldStore(g.ID, 0), g.Name).WithSeed(g.Seed)
	if _, err := eng.CreateGalaxy(ctx, engine.GalaxyOptions{Species: behaviour.GalaxySpecies}); err != nil {
		t.Fatal(err)
	}
	if err := eng.CreateHomeSystemTemplates(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.CreateSpecies(ctx, cfgs, behaviour.SpeciesRadius); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
		t.Fatal(err)
	}

	w0, err := d.WorldStore(g.ID, 0).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	scans0, err := d.LatestSystemScans(ctx, g.ID, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(scans0) != 1 || scans0[0].Turn != 0 {
		t.Fatalf("turn 0 scans of species 1 = %+v, want only its home system on turn 0", scans0)
	}
	var other *model.System
	for _, s := range w0.Systems {
		if s.X != scans0[0].X || s.Y != scans0[0].Y || s.Z != scans0[0].Z {
			other = s
			break
		}
	}
	if other == nil {
		t.Fatalf("expected an unscanned system")
	}
	scanOther := func(w *model.World, turn int) {
		w.SystemScans = append(w.SystemScans, model.SystemScan{
			SpeciesID: 1, X: other.X, Y: other.Y, Z: other.Z, Turn: turn, Seq: len(w.SystemScans), NumPlanets: 0,
		})
	}

	// Turn 1: species 1 scans other.
	w1, err := d.WorldStore(g.ID, 1).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	scanOther(w1, 1)
	if err := d.WorldStore(g.ID, 1).IngestWorld(ctx, "", w1); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}

	// Turn 2: no scan of other (remains scanned_turn 1).
	w2, err := d.WorldStore(g.ID, 2).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.WorldStore(g.ID, 2).IngestWorld(ctx, "", w2); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 2); err != nil {
		t.Fatal(err)
	}

	// Turn 3: species 1 re-scans other.
	w3, err := d.WorldStore(g.ID, 3).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	scanOther(w3, 3)
	if err := d.WorldStore(g.ID, 3).IngestWorld(ctx, "", w3); err != nil {
		t.Fatal(err)
	}

	checkOther := func(turn int, wantScanned bool, wantTurn int) {
		t.Helper()
		ev, ok, err := d.LatestSystemScan(ctx, g.ID, 1, other.X, other.Y, other.Z, turn)
		if err != nil {
			t.Fatalf("turn %d: %v", turn, err)
		}
		if ok != wantScanned || (ok && ev.Turn != wantTurn) {
			t.Errorf("turn %d: scanned = %v on turn %d, want %v on turn %d", turn, ok, ev.Turn, wantScanned, wantTurn)
		}
	}
	checkOther(0, false, 0)
	checkOther(1, true, 1)
	checkOther(2, true, 1)
	checkOther(3, true, 3)
}
