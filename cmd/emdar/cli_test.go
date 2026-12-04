package main

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/model"
	"github.com/peterbourgon/ff/v4"
)

func runCLI(t *testing.T, args ...string) {
	t.Helper()
	if err := runCLIErr(t, args...); err != nil {
		t.Fatalf("emdar %v: %v", args, err)
	}
}

func runCLIErr(t *testing.T, args ...string) error {
	t.Helper()
	rootFlags := ff.NewFlagSet("emdar")
	dbPath := rootFlags.StringLong("db-path", ".", "Directory containing emdar.db")
	rootCmd := &ff.Command{
		Name:  "emdar",
		Flags: rootFlags,
		Subcommands: []*ff.Command{
			newDBCmd(rootFlags, dbPath),
			newGameCmd(rootFlags, dbPath),
			newSetupCmd(rootFlags, dbPath),
			newOrdersCmd(rootFlags, dbPath),
			newRunCmd(rootFlags, dbPath),
			newTurnCmd(rootFlags, dbPath),
			newCorrectCmd(rootFlags, dbPath),
			newReportCmd(rootFlags, dbPath),
			newViewCmd(rootFlags, dbPath),
			newScriptCmd(rootFlags, dbPath),
			newVersionCmd(rootFlags),
		},
	}
	return rootCmd.ParseAndRun(t.Context(), args)
}

func TestMultiGameCLI(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join("..", "..", "testdata", "behaviour", "species.cfg")
	rptOut := filepath.Join(dir, "reports")

	// Initialize one temporal database for multiple games.
	runCLI(t, "--db-path", dir, "db", "create")
	runCLI(t, "--db-path", dir, "db", "info")

	// Create and set up two independent games.
	runCLI(t, "--db-path", dir, "game", "create", "--name", "alpha", "--seed", "1001")
	runCLI(t, "--db-path", dir, "game", "create", "--name", "beta", "--seed", "2002")

	runCLI(t, "--db-path", dir, "setup", "all", "--game", "alpha", "--config", cfg, "--species", "9", "--release")
	runCLI(t, "--db-path", dir, "setup", "all", "--game", "beta", "--config", cfg, "--species", "9", "--release")

	// Run turn 1 for alpha as a candidate, discard it, then re-run and release.
	runCLI(t, "--db-path", dir, "orders", "generate", "--game", "alpha", "--submit")
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "alpha")
	runCLI(t, "--db-path", dir, "turn", "discard", "--game", "alpha")
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "alpha", "--release")

	// Run turns 1 and 2 for beta with --default-orders --release.
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "beta", "--default-orders", "--release")
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "beta", "--default-orders", "--release")

	// Export reports and inspect views across games and historical turns.
	runCLI(t, "--db-path", dir, "report", "write", "--game", "alpha", "--turn", "1", "--out", rptOut)
	runCLI(t, "--db-path", dir, "view", "stats", "--game", "beta", "--turn", "0")
	runCLI(t, "--db-path", dir, "view", "stats", "--game", "beta", "--turn", "2")
	runCLI(t, "--db-path", dir, "game", "list")

	// Verify final DB state.
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	a, err := d.GameByName(t.Context(), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.GameByName(t.Context(), "beta")
	if err != nil {
		t.Fatal(err)
	}
	if a.ReleasedTurn != 1 || a.OpenTurn != 2 {
		t.Fatalf("alpha turns: released=%d open=%d, want 1, 2", a.ReleasedTurn, a.OpenTurn)
	}
	if b.ReleasedTurn != 2 || b.OpenTurn != 3 {
		t.Fatalf("beta turns: released=%d open=%d, want 2, 3", b.ReleasedTurn, b.OpenTurn)
	}
}

// TestCorrectionsCLI checks that a gamemaster correction survives discarding
// and re-running the open turn, that a withdrawn one is left out, and that a
// released turn's corrections are history.
func TestCorrectionsCLI(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join("..", "..", "testdata", "behaviour", "species.cfg")
	cli := func(args ...string) { t.Helper(); runCLI(t, append([]string{"--db-path", dir}, args...)...) }
	cliErr := func(args ...string) error {
		t.Helper()
		return runCLIErr(t, append([]string{"--db-path", dir}, args...)...)
	}

	cli("db", "create")
	cli("game", "create", "--name", "alpha", "--seed", "1001")
	if err := cliErr("correct", "species", "--game", "alpha", "--species", "1", "gv", "40"); err == nil {
		t.Fatal("correct on turn 0: got nil error")
	}
	cli("setup", "all", "--game", "alpha", "--config", cfg, "--release")

	// Corrections the engine refuses are not stored.
	for _, args := range [][]string{
		{"gv"},
		{"warp", "9"},
		{"gv", "-1"},
	} {
		if err := cliErr(append([]string{"correct", "species", "--game", "alpha", "--species", "1"}, args...)...); err == nil {
			t.Fatalf("correct %v: got nil error", args)
		}
	}
	if err := cliErr("correct", "species", "--game", "alpha", "--species", "9", "gv", "40"); err == nil {
		t.Fatal("correct missing species: got nil error")
	}

	cli("correct", "species", "--game", "alpha", "--species", "1", "gv", "40", "govt-type", "Corrected Regime")
	cli("correct", "species", "--game", "alpha", "--species", "2", "ml", "30")
	cli("correct", "list", "--game", "alpha")

	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := t.Context()
	g, err := d.GameByName(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	species := func(turnNo, spNo int) *model.Species {
		t.Helper()
		w, err := d.WorldStore(g.ID, turnNo).LoadWorld(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		return w.SpeciesByNumber(spNo)
	}
	before1, before2 := species(0, 1), species(0, 2)
	if before1.TechLevel[model.GV] >= 40 || before2.TechLevel[model.ML] >= 30 {
		t.Fatalf("setup levels already at the corrected values: gv %d, ml %d",
			before1.TechLevel[model.GV], before2.TechLevel[model.ML])
	}
	corrected := func(wantML bool) {
		t.Helper()
		sp1, sp2 := species(1, 1), species(1, 2)
		if sp1.TechLevel[model.GV] < 40 || sp1.GovtType != "Corrected Regime" {
			t.Fatalf("species 1 after run: gv %d govt-type %q, want gv >= 40 and the corrected type",
				sp1.TechLevel[model.GV], sp1.GovtType)
		}
		if got := sp2.TechLevel[model.ML] >= 30; got != wantML {
			t.Fatalf("species 2 after run: ml %d, corrected = %v, want %v", sp2.TechLevel[model.ML], got, wantML)
		}
	}

	// A run applies the corrections, and a discard followed by a rerun
	// applies them again instead of losing them.
	cli("run", "turn", "--game", "alpha", "--default-orders")
	corrected(true)
	cli("turn", "discard", "--game", "alpha")
	if sp := species(1, 1); sp.TechLevel[model.GV] != before1.TechLevel[model.GV] {
		t.Fatalf("after discard: gv %d, want the released %d", sp.TechLevel[model.GV], before1.TechLevel[model.GV])
	}
	cli("run", "turn", "--game", "alpha", "--default-orders")
	corrected(true)

	// A withdrawn correction is left out of the next run.
	cs, err := d.Corrections(ctx, g.ID, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 3 || cs[2].SpeciesNo != 2 || cs[2].Field != "ml" {
		t.Fatalf("corrections = %+v, want 3 ending with species 2 ml", cs)
	}
	cli("correct", "withdraw", "--game", "alpha", "--id", strconv.FormatInt(cs[2].ID, 10))
	cli("run", "turn", "--game", "alpha", "--default-orders", "--release")
	corrected(false)

	// The released turn's corrections are history: they cannot be withdrawn,
	// and turn 2 carries the corrected state forward without any of its own.
	if err := cliErr("correct", "withdraw", "--game", "alpha", "--id", strconv.FormatInt(cs[0].ID, 10)); err == nil {
		t.Fatal("withdraw on released turn: got nil error")
	}
	cli("correct", "list", "--game", "alpha", "--turn", "1", "--all")
	cli("run", "turn", "--game", "alpha", "--default-orders", "--release")
	if sp := species(2, 1); sp.TechLevel[model.GV] < 40 {
		t.Fatalf("turn 2: gv %d, want >= 40", sp.TechLevel[model.GV])
	}
}
