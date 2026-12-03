// Package behaviour_test holds the behaviour suite: the tests that define
// "plays very closely to the original" on game state, running directly
// against emdar's temporal SQLite database.
package behaviour_test

import (
	"fmt"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/engine/behaviour"
	"github.com/mdhender/emdar/internal/model"
)

// root is the root of the repository, relative to this package.
const root = "../../.."

// game is one game the suite plays.
type game = behaviour.Game

// step is one phase of one turn of a game, with the state before and after
// it.
type step struct {
	game          string
	turn          int // 1-based turn of the game, not the galaxy's turn number
	phase         string
	before, after *model.World
	orders        engine.Orders // the turn's orders
}

// String names the step for failure messages, e.g. "jump/t2 after jump".
func (s step) String() string {
	return fmt.Sprintf("%s/t%d after %s", s.game, s.turn, s.phase)
}

// allGames returns the default-orders game and every scenario under
// testdata/scenarios, in name order.
func allGames(t *testing.T) []game {
	t.Helper()
	games, err := behaviour.AllGames(root)
	if err != nil {
		t.Fatal(err)
	}
	return games
}

// loadGame reads the named game's orders and setup.
func loadGame(t *testing.T, name string) game {
	t.Helper()
	g, err := behaviour.LoadGame(root, name)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// newTemporalGame returns a fresh in-memory temporal DB and a created game
// with species anchor rows pre-registered for the behaviour suite's species.
func newTemporalGame(t *testing.T, seed uint64) (*db.DB, *db.Game) {
	t.Helper()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	g, err := d.CreateGame(t.Context(), "behaviour", "behaviour suite", seed)
	if err != nil {
		t.Fatal(err)
	}
	cfgs, err := behaviour.Species(root)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfgs {
		if _, err := d.EnsureSpecies(t.Context(), g.ID, i+1); err != nil {
			t.Fatal(err)
		}
	}
	return d, g
}

// newEngine returns an engine bound to turn 0 of a fresh temporal game.
func newEngine(t *testing.T, seed uint64) *engine.Engine {
	t.Helper()
	d, g := newTemporalGame(t, seed)
	return engine.New(d.WorldStore(g.ID, 0), "behaviour").WithSeed(seed)
}

// setUp creates g's starting state in eng's game.
func setUp(t *testing.T, eng *engine.Engine, g game) {
	t.Helper()
	if err := behaviour.SetUp(t.Context(), eng, g, root); err != nil {
		t.Fatal(err)
	}
}

// startWorld returns g's starting state.
func startWorld(t *testing.T, g game) *model.World {
	t.Helper()
	eng := newEngine(t, engine.DefaultSeed)
	setUp(t, eng, g)
	w, err := eng.LoadWorld(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// play runs every turn of g through the engine and temporal database with the
// default seed. After every phase it checks the invariants, then calls visit,
// if not nil, with the step. It returns the final state.
func play(t *testing.T, g game, visit func(step)) *model.World {
	t.Helper()
	ctx := t.Context()
	d, dg := newTemporalGame(t, engine.DefaultSeed)
	setupEng := engine.New(d.WorldStore(dg.ID, 0), "behaviour").WithSeed(engine.DefaultSeed)
	setUp(t, setupEng, g)
	if err := d.ReleaseTurn(ctx, dg.ID, 0); err != nil {
		t.Fatal(err)
	}
	note, err := behaviour.NoOrdersNote(root)
	if err != nil {
		t.Fatal(err)
	}
	var before *model.World
	for k, orders := range g.Turns {
		turnNo := k + 1
		eng := engine.New(d.WorldStore(dg.ID, turnNo), "behaviour").WithSeed(engine.DefaultSeed)
		if orders == nil {
			if orders, err = eng.CreateOrders(ctx, note, func(int) bool { return true }); err != nil {
				t.Fatal(err)
			}
		}
		if before, err = eng.LoadWorld(ctx); err != nil {
			t.Fatal(err)
		}
		for _, phase := range engine.PhaseNames() {
			if err := eng.RunPhase(ctx, phase, orders); err != nil {
				t.Fatalf("%s/t%d: %v", g.Name, turnNo, err)
			}
			after, err := eng.LoadWorld(ctx)
			if err != nil {
				t.Fatal(err)
			}
			s := step{game: g.Name, turn: turnNo, phase: phase, before: before, after: after, orders: orders}
			for _, msg := range checkInvariants(s) {
				t.Errorf("%s: invariant: %s", s, msg)
			}
			if visit != nil {
				visit(s)
			}
			before = after
		}
		if err := d.ReleaseTurn(ctx, dg.ID, turnNo); err != nil {
			t.Fatal(err)
		}
	}
	return before
}
