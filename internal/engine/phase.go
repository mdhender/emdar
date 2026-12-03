package engine

import (
	"context"
	"fmt"
	"maps"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/engine/rng"
	"github.com/mdhender/emdar/internal/model"
)

// Phase names, in the order a turn runs them. All but two match the C
// engine's subcommand that runs the same phase. The two are the strike part
// of the turn: strike-locations is `locations` run a second time, to rebuild
// the index after the jumps, and strike is `combat --strike`, which runs the
// START STRIKES orders.
const (
	PhaseLocations    = "locations"
	PhaseCombat       = "combat"
	PhasePreDeparture = "pre-departure"
	PhaseJump         = "jump"
	PhaseProduction   = "production"
	PhasePostArrival  = "post-arrival"
	PhaseStrikeLocs   = "strike-locations"
	PhaseStrike       = "strike"
	PhaseFinish       = "finish"
)

// PhaseNames returns the turn phases in run order.
func PhaseNames() []string {
	return []string{
		PhaseLocations, PhaseCombat, PhasePreDeparture, PhaseJump,
		PhaseProduction, PhasePostArrival, PhaseStrikeLocs, PhaseStrike,
		PhaseFinish,
	}
}

// Orders holds each species' raw order text for the turn, keyed by 1-based
// species number. Phases parse the sections they consume.
type Orders map[int][]byte

// PhaseState is what a phase works on: the game World, which it mutates in
// place, the turn's orders, and the random numbers it draws.
type PhaseState struct {
	World  *model.World
	Orders Orders
	// Rand is the C engine's Algorithm M generator, freshly seeded for the
	// phase.
	Rand rng.Scoped
}

// SectionOrders parses one species' orders for the section that grammar g
// describes. A species with no orders has no section.
func (st *PhaseState) SectionOrders(speciesNumber int, g orders.Grammar) orders.Orders {
	return orders.Parse(st.Orders[speciesNumber], g)
}

// PhaseFunc runs one turn phase.
type PhaseFunc func(ctx context.Context, st *PhaseState) error

// PhaseRegistry maps a phase name to the function that runs it.
type PhaseRegistry map[string]PhaseFunc

// DefaultPhases returns the phases fh implements. It returns a fresh map on
// every call, so callers may add to it without affecting other engines.
func DefaultPhases() PhaseRegistry {
	return PhaseRegistry{
		PhaseLocations:    runLocations,
		PhaseCombat:       runCombat,
		PhasePreDeparture: runPreDeparture,
		PhaseJump:         runJump,
		PhaseProduction:   runProduction,
		PhasePostArrival:  runPostArrival,
		PhaseStrikeLocs:   runLocations,
		PhaseStrike:       runStrike,
		PhaseFinish:       runFinish,
	}
}

// UnknownPhaseError reports a request to run a phase the engine has no
// implementation for.
type UnknownPhaseError struct{ Name string }

func (e *UnknownPhaseError) Error() string {
	return fmt.Sprintf("engine: no implementation for phase %q", e.Name)
}

// WithPhase registers fn as the implementation of the named phase on this
// engine, replacing any earlier one.
func (e *Engine) WithPhase(name string, fn PhaseFunc) *Engine {
	if e.phases == nil {
		e.phases = DefaultPhases()
	}
	e.phases[name] = fn
	return e
}

// Phases returns a copy of the phases registered on this engine.
func (e *Engine) Phases() PhaseRegistry {
	return maps.Clone(e.phases)
}

// RunPhase runs one phase against the game state in the store: it loads the
// World, runs the phase with the given orders, and persists the result.
func (e *Engine) RunPhase(ctx context.Context, name string, orders Orders) error {
	fn, ok := e.phases[name]
	if !ok {
		return &UnknownPhaseError{Name: name}
	}
	w, err := e.LoadWorld(ctx)
	if err != nil {
		return fmt.Errorf("phase %s: load: %w", name, err)
	}
	if err := fn(ctx, &PhaseState{World: w, Orders: orders, Rand: rng.NewAlgorithmM(e.seed)}); err != nil {
		return fmt.Errorf("phase %s: %w", name, err)
	}
	if err := e.IngestWorld(ctx, w); err != nil {
		return fmt.Errorf("phase %s: persist: %w", name, err)
	}
	return nil
}
