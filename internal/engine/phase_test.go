package engine_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

func newTestGame(t *testing.T) (*db.DB, *db.Game) {
	t.Helper()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	g, err := d.CreateGame(t.Context(), "test", "phase test", engine.DefaultSeed)
	if err != nil {
		t.Fatal(err)
	}
	return d, g
}

// TestRunPhaseUnknown checks that running an unregistered phase is an error
// and leaves the store alone.
func TestRunPhaseUnknown(t *testing.T) {
	d, g := newTestGame(t)
	eng := engine.New(d.WorldStore(g.ID, 0), "g")
	err := eng.RunPhase(t.Context(), "no-such-phase", nil)
	if e, ok := errors.AsType[*engine.UnknownPhaseError](err); !ok || e.Name != "no-such-phase" {
		t.Fatalf("RunPhase: got %v, want UnknownPhaseError", err)
	}
}

// TestRunPhasePersists checks that RunPhase hands the phase the stored World
// and the orders, and persists what the phase changed.
func TestRunPhasePersists(t *testing.T) {
	ctx := t.Context()
	d, g := newTestGame(t)
	eng := engine.New(d.WorldStore(g.ID, 0), "g")
	if err := eng.IngestWorld(ctx, &model.World{Galaxy: model.Galaxy{TurnNumber: 3, Radius: 10}}); err != nil {
		t.Fatal(err)
	}
	var gotOrders []byte
	eng.WithPhase(engine.PhaseFinish, func(_ context.Context, st *engine.PhaseState) error {
		gotOrders = st.Orders[1]
		st.World.Galaxy.TurnNumber++
		return nil
	})
	if err := eng.RunPhase(ctx, engine.PhaseFinish, engine.Orders{1: []byte("START COMBAT\n")}); err != nil {
		t.Fatal(err)
	}
	if string(gotOrders) != "START COMBAT\n" {
		t.Errorf("phase saw orders %q", gotOrders)
	}
	w, err := eng.LoadWorld(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if w.Galaxy.TurnNumber != 4 {
		t.Errorf("turn number after phase = %d, want 4", w.Galaxy.TurnNumber)
	}
}

// TestRunPhaseLogPersists checks that what a phase appends to a species log
// persists through the temporal database.
func TestRunPhaseLogPersists(t *testing.T) {
	ctx := t.Context()
	d, g := newTestGame(t)
	if _, err := d.EnsureSpecies(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	eng := engine.New(d.WorldStore(g.ID, 0), "g")
	w := &model.World{
		Galaxy:  model.Galaxy{TurnNumber: 1, NumSpecies: 1, DNumSpecies: 1, Radius: 10},
		Species: []*model.Species{{ID: 1, Name: "Humans", Log: []byte("Start of turn.\n")}},
	}
	if err := eng.IngestWorld(ctx, w); err != nil {
		t.Fatal(err)
	}
	eng.WithPhase(engine.PhaseCombat, func(_ context.Context, st *engine.PhaseState) error {
		st.World.SpeciesByNumber(1).Logf("Battle at %d %d %d.\n", 1, 2, 3)
		return nil
	})
	if err := eng.RunPhase(ctx, engine.PhaseCombat, nil); err != nil {
		t.Fatal(err)
	}
	got, err := eng.LoadWorld(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const want = "Start of turn.\nBattle at 1 2 3.\n"
	if log := string(got.SpeciesByNumber(1).Log); log != want {
		t.Errorf("log = %q, want %q", log, want)
	}
}
