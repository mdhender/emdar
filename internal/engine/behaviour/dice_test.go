package behaviour_test

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/engine/rng"
	"github.com/mdhender/emdar/internal/model"
)

// A diceCheck is a statistical check of a rule that rolls dice: it runs one
// phase of one game from the same state under many seeds and counts how
// often each outcome happens. The expected rates are in diceOdds.
type diceCheck struct {
	name  string
	game  string
	turn  int
	phase string
	// orders, if not nil, replaces some species' orders for the phase.
	orders engine.Orders
	// outcomes lists the outcomes that happened in w after the phase.
	outcomes func(w *model.World) []string
}

// diceChecks are the random rules the suite checks.
var diceChecks = []diceCheck{
	{
		name: "jump", game: "jump", turn: 2, phase: engine.PhaseJump,
		// A jump of 5 parsecs at gravitics 1 has a 25% mishap chance.
		orders: engine.Orders{1: []byte("START JUMPS\n    JUMP CT Voyager, 22 25 20\nEND\n")},
		outcomes: func(w *model.World) []string {
			sh := liveShip(w.SpeciesByNumber(1), "Voyager")
			switch {
			case sh == nil:
				return []string{"destroyed"}
			case sh.X == 22 && sh.Y == 25 && sh.Z == 20:
				return []string{"arrives"}
			}
			return []string{"misjumps"}
		},
	},
	{
		name: "battle", game: "combat", turn: 3, phase: engine.PhaseCombat,
		outcomes: func(w *model.World) []string {
			var out []string
			if liveShip(w.SpeciesByNumber(1), "Avenger") == nil {
				out = append(out, "Avenger destroyed")
			}
			if liveShip(w.SpeciesByNumber(2), "Defiant") == nil {
				out = append(out, "Defiant destroyed")
			}
			return out
		},
	},
	{
		name: "forced jump", game: "combat-units", turn: 3, phase: engine.PhaseCombat,
		// A starbase carrying forced jump and forced misjump units against
		// an escort.
		outcomes: func(w *model.World) []string {
			sh := liveShip(w.SpeciesByNumber(2), "Raider")
			switch {
			case sh == nil:
				return []string{"Raider destroyed"}
			case sh.Status == model.ForcedJump:
				return []string{"Raider forced to jump"}
			}
			return nil
		},
	},
	{
		name: "withdrawal", game: "combat-outcomes", turn: 4, phase: engine.PhaseCombat,
		// Two corvettes with WITHDRAW 0 100 40 under attack: losing one is
		// losing 50% of the fleet.
		outcomes: func(w *model.World) []string {
			var out []string
			for _, name := range []string{"One", "Two"} {
				sh := liveShip(w.SpeciesByNumber(2), name)
				switch {
				case sh == nil:
					out = append(out, name+" destroyed")
				case sh.Status == model.JumpedInCombat:
					out = append(out, name+" withdraws")
				}
			}
			return out
		},
	},
}

// diceSeed returns the i-th seed of a statistical check. The seeds are
// spread over the whole range, as consecutive small seeds would start the
// generator in similar states.
func diceSeed(i int) uint64 {
	z := uint64(i+1) * 0x9E3779B97F4A7C15
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	return z ^ (z >> 31)
}

// startOf plays g through fh up to the given phase of the given turn and
// returns the state before that phase and the orders it runs with.
func startOf(t *testing.T, g game, turn int, phase string) (*model.World, engine.Orders) {
	t.Helper()
	var pre *model.World
	var orders engine.Orders
	g.Turns = g.Turns[:turn]
	play(t, g, func(s step) {
		if s.turn == turn && pre == nil && slices.Index(engine.PhaseNames(), s.phase)+1 == slices.Index(engine.PhaseNames(), phase) {
			pre, orders = s.after, s.orders
		}
	})
	if pre == nil {
		t.Fatalf("%s has no %s phase on turn %d", g.Name, phase, turn)
	}
	return pre, orders
}

// rates runs the check from pre under diceSeeds seeds through fh and returns
// how often each outcome happened. It checks the invariants after every run.
func (c diceCheck) rates(t *testing.T, pre *model.World, orders engine.Orders) map[string]float64 {
	t.Helper()
	run := engine.DefaultPhases()[c.phase]
	counts := map[string]int{}
	for i := range diceSeeds {
		w := cloneWorld(pre)
		st := &engine.PhaseState{World: w, Orders: orders, Rand: rng.NewAlgorithmM(diceSeed(i))}
		if err := run(context.Background(), st); err != nil {
			t.Fatal(err)
		}
		s := step{game: c.game, turn: c.turn, phase: c.phase, before: pre, after: w}
		for _, msg := range checkInvariants(s) {
			t.Fatalf("%s with seed %d: invariant: %s", s, diceSeed(i), msg)
		}
		for _, o := range c.outcomes(w) {
			counts[o]++
		}
	}
	out := map[string]float64{}
	for o, n := range counts {
		out[o] = float64(n) / diceSeeds
	}
	return out
}

// checkRates fails the test when a rate is outside the bounds of the
// expected one: four standard deviations of the rate over diceSeeds runs,
// and at least half a percentage point.
func checkRates(t *testing.T, name string, got map[string]float64) {
	t.Helper()
	want := diceOdds[name]
	for _, o := range slices.Sorted(maps.Keys(got)) {
		if _, ok := want[o]; !ok {
			t.Errorf("%s: %s happened in %.4f of runs, and diceOdds has no rate for it", name, o, got[o])
		}
	}
	for _, o := range slices.Sorted(maps.Keys(want)) {
		p := want[o]
		tol := max(4*math.Sqrt(p*(1-p)/diceSeeds), 0.005)
		if math.Abs(got[o]-p) > tol {
			t.Errorf("%s: %s happened in %.4f of runs, want %.4f ± %.4f", name, o, got[o], p, tol)
		}
	}
}

// TestDiceRates checks each random rule's outcome rates in fh against the C
// engine's.
func TestDiceRates(t *testing.T) {
	for _, c := range diceChecks {
		t.Run(c.name, func(t *testing.T) {
			pre, orders := startOf(t, loadGame(t, c.game), c.turn, c.phase)
			orders = maps.Clone(orders)
			maps.Copy(orders, c.orders)
			got := c.rates(t, pre, orders)
			t.Logf("rates over %d seeds: %v", diceSeeds, formatRates(got))
			checkRates(t, c.name, got)
		})
	}
}

// formatRates renders rates for a log line.
func formatRates(r map[string]float64) string {
	s := ""
	for _, o := range slices.Sorted(maps.Keys(r)) {
		s += fmt.Sprintf("%q: %s, ", o, strconv.FormatFloat(r[o], 'f', 4, 64))
	}
	return s
}

// cloneWorld returns a deep copy of w.
func cloneWorld(w *model.World) *model.World {
	c := *w
	c.Systems = nil
	for _, s := range w.Systems {
		sc := *s
		sc.Planets = nil
		for _, p := range s.Planets {
			pc := *p
			pc.System = &sc
			sc.Planets = append(sc.Planets, &pc)
		}
		c.Systems = append(c.Systems, &sc)
	}
	c.Species = nil
	for _, sp := range w.Species {
		spc := *sp
		spc.Log = slices.Clone(sp.Log)
		spc.Namplas, spc.Ships = nil, nil
		for _, np := range sp.Namplas {
			npc := *np
			spc.Namplas = append(spc.Namplas, &npc)
		}
		for _, sh := range sp.Ships {
			shc := *sh
			spc.Ships = append(spc.Ships, &shc)
		}
		c.Species = append(c.Species, &spc)
	}
	c.Locations = slices.Clone(w.Locations)
	c.Transactions = slices.Clone(w.Transactions)
	c.Messages = maps.Clone(w.Messages)
	c.Resolve()
	return &c
}
