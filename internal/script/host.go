// Package script runs read-only Starlark scripts against one game.
//
// A script reaches the game only through the predeclared emdar module (see
// docs/scripting.md). Every query reads the world as of a turn, chosen with
// the as_of argument, so a script never parses reports or queries the
// database.
package script

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/mdhender/emdar/internal/model"
	"go.starlark.net/lib/json"
	"go.starlark.net/lib/math"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.starlark.net/syntax"
)

// DefaultMaxSteps caps the Starlark execution steps a script may take. The
// count is deterministic, so a runaway script fails the same way every time.
const DefaultMaxSteps = 100_000_000

// fileOptions is the Starlark dialect scripts are written in. Plain Starlark
// rejects top-level if and for, while loops, recursion and global
// reassignment: limits meant for build files that only get in the way of
// scripts. The step cap bounds the loops these options allow.
var fileOptions = &syntax.FileOptions{
	Set:             true,
	While:           true,
	TopLevelControl: true,
	GlobalReassign:  true,
	Recursion:       true,
}

// Game describes the game a script runs against.
type Game struct {
	ID              int64
	Name            string
	Seed            uint64
	OpenTurn        int
	HasOpenTurn     bool
	ReleasedTurn    int
	HasReleasedTurn bool
}

// Loader returns the game's world as of a turn. The host never changes the
// world it is given.
type Loader func(ctx context.Context, turn int) (*model.World, error)

// KnowledgeProvider supplies species-scoped scan and wormhole observations as
// of a turn without exposing other species' or omniscient world state.
type KnowledgeProvider interface {
	LatestSystemScan(ctx context.Context, speciesNo, x, y, z, turn int) (model.SystemScan, bool, error)
	LatestSystemScans(ctx context.Context, speciesNo, turn int) ([]model.SystemScan, error)
	LatestWormholeDests(ctx context.Context, speciesNo, turn int) ([]model.WormholeDest, error)
}

// Host runs scripts against one game under a fixed scope: the gamemaster
// (species 0), who sees everything, or one species, which sees only its own
// species, colonies and ships, and the systems it has scanned, and only as
// of released turns.
type Host struct {
	game      Game
	load      Loader
	knowledge KnowledgeProvider
	species   int
	out       io.Writer
	maxSteps  uint64

	ctx    context.Context
	worlds map[int]*model.World
}

// New returns a host for game. species is 0 for the gamemaster scope or a
// species number for that species' scope.
func New(game Game, load Loader, species int) *Host {
	return &Host{game: game, load: load, species: species, out: os.Stdout, maxSteps: DefaultMaxSteps}
}

// SetKnowledge configures the species-scoped knowledge-event provider used by
// emdar.scan, emdar.scans, and emdar.systems in species scope.
func (h *Host) SetKnowledge(kp KnowledgeProvider) { h.knowledge = kp }

// SetOutput redirects what the script prints to w.
func (h *Host) SetOutput(w io.Writer) { h.out = w }

// SetMaxSteps changes the cap on the script's execution steps.
func (h *Host) SetMaxSteps(n uint64) { h.maxSteps = n }

// Run executes the script in filename, read from src when src is not nil
// (as starlark.ExecFile takes it), with args as emdar.args. Starlark has no
// I/O, clock or randomness, and load() is disabled, so the script reaches
// the game only through the emdar module. The deterministic math and json
// modules are predeclared too.
func (h *Host) Run(ctx context.Context, filename string, src any, args []string) error {
	h.ctx = ctx
	h.worlds = map[int]*model.World{}
	defer func() { h.ctx, h.worlds = nil, nil }()

	thread := &starlark.Thread{
		Name:  "script",
		Print: func(_ *starlark.Thread, msg string) { fmt.Fprintln(h.out, msg) },
	}
	thread.SetMaxExecutionSteps(h.maxSteps)

	argv := make([]starlark.Value, len(args))
	for i, a := range args {
		argv[i] = starlark.String(a)
	}
	members := starlark.StringDict{
		"game":      h.gameValue(),
		"scope":     h.scopeValue(),
		"args":      starlark.Tuple(argv),
		"turns":     starlark.NewBuiltin("emdar.turns", h.turns),
		"species":   starlark.NewBuiltin("emdar.species", h.speciesFn),
		"colonies":  starlark.NewBuiltin("emdar.colonies", h.colonies),
		"ships":     starlark.NewBuiltin("emdar.ships", h.ships),
		"systems":   starlark.NewBuiltin("emdar.systems", h.systems),
		"scan":      starlark.NewBuiltin("emdar.scan", h.scan),
		"scans":     starlark.NewBuiltin("emdar.scans", h.scans),
		"log":       starlark.NewBuiltin("emdar.log", h.log),
		"sightings": starlark.NewBuiltin("emdar.sightings", h.sightings),
	}
	predeclared := starlark.StringDict{
		"emdar": &starlarkstruct.Module{Name: "emdar", Members: members},
		"math":  math.Module,
		"json":  json.Module,
	}
	_, err := starlark.ExecFileOptions(fileOptions, thread, filename, src, predeclared)
	if evalErr, ok := errors.AsType[*starlark.EvalError](err); ok {
		return errors.New(evalErr.Backtrace())
	}
	return err
}

func (h *Host) gameValue() starlark.Value {
	seed := starlark.Value(starlark.None)
	if h.species == 0 {
		seed = starlark.MakeUint64(h.game.Seed)
	}
	return newStruct(starlark.StringDict{
		"id":            starlark.MakeInt64(h.game.ID),
		"name":          starlark.String(h.game.Name),
		"seed":          seed,
		"open_turn":     optInt(h.game.OpenTurn, h.game.HasOpenTurn),
		"released_turn": optInt(h.game.ReleasedTurn, h.game.HasReleasedTurn),
	})
}

func (h *Host) scopeValue() starlark.Value {
	if h.species == 0 {
		return starlark.None
	}
	return starlark.MakeInt(h.species)
}

// turns returns every turn of the game the scope may read.
func (h *Host) turns(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	if err := starlark.UnpackPositionalArgs(fn.Name(), args, kwargs, 0); err != nil {
		return nil, err
	}
	last := h.lastReadable()
	var out []starlark.Value
	for t := 0; t <= last; t++ {
		released := h.game.HasReleasedTurn && t <= h.game.ReleasedTurn
		out = append(out, newStruct(starlark.StringDict{
			"turn":     starlark.MakeInt(t),
			"released": starlark.Bool(released),
		}))
	}
	return starlark.NewList(out), nil
}

// lastReadable returns the last turn the scope may read, or -1 when there
// is none: the open turn for the gamemaster, the last released turn for a
// species.
func (h *Host) lastReadable() int {
	switch {
	case h.species == 0 && h.game.HasOpenTurn:
		return h.game.OpenTurn
	case h.game.HasReleasedTurn:
		return h.game.ReleasedTurn
	}
	return -1
}

// world resolves an as_of argument and returns the world as of that turn.
// None means the last released turn, or the open turn when none is
// released (as emdar view reads).
func (h *Host) world(fn string, asOf starlark.Value) (*model.World, int, error) {
	turn := -1
	switch {
	case asOf == nil || asOf == starlark.None:
		switch {
		case h.game.HasReleasedTurn:
			turn = h.game.ReleasedTurn
		case h.species == 0 && h.game.HasOpenTurn:
			turn = h.game.OpenTurn
		default:
			return nil, 0, fmt.Errorf("%s: game %q has no turn this scope may read", fn, h.game.Name)
		}
	default:
		t, err := starlark.AsInt32(asOf)
		if err != nil {
			return nil, 0, fmt.Errorf("%s: as_of: %v", fn, err)
		}
		if t < 0 || t > h.lastReadable() {
			return nil, 0, fmt.Errorf("%s: as_of %d is not a turn this scope may read (0 to %d)", fn, t, h.lastReadable())
		}
		turn = t
	}
	w, err := h.loadWorld(fn, turn)
	if err != nil {
		return nil, 0, err
	}
	return w, turn, nil
}

// loadWorld returns the cached world for turn, loading it when not yet cached.
func (h *Host) loadWorld(fn string, turn int) (*model.World, error) {
	if w, ok := h.worlds[turn]; ok {
		return w, nil
	}
	w, err := h.load(h.ctx, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load turn %d: %w", fn, turn, err)
	}
	h.worlds[turn] = w
	return w, nil
}

func findSystem(w *model.World, x, y, z int) *model.System {
	for _, s := range w.Systems {
		if s.X == x && s.Y == y && s.Z == z {
			return s
		}
	}
	return nil
}

// speciesList resolves an optional species argument to the species a query
// covers: the given one, or every species the scope sees when it is None.
func (h *Host) speciesList(fn string, w *model.World, arg starlark.Value) ([]*model.Species, error) {
	if arg == nil || arg == starlark.None {
		if h.species != 0 {
			sp := w.SpeciesByNumber(h.species)
			if sp == nil {
				return nil, fmt.Errorf("%s: species %d is not in the game", fn, h.species)
			}
			return []*model.Species{sp}, nil
		}
		return w.Species, nil
	}
	sp, err := h.oneSpecies(fn, w, arg)
	if err != nil {
		return nil, err
	}
	return []*model.Species{sp}, nil
}

// oneSpecies resolves a species number the scope must be allowed to see.
func (h *Host) oneSpecies(fn string, w *model.World, arg starlark.Value) (*model.Species, error) {
	n, err := starlark.AsInt32(arg)
	if err != nil {
		return nil, fmt.Errorf("%s: species: %v", fn, err)
	}
	if h.species != 0 && n != h.species {
		return nil, fmt.Errorf("%s: species %d is not visible to species %d", fn, n, h.species)
	}
	sp := w.SpeciesByNumber(n)
	if sp == nil {
		return nil, fmt.Errorf("%s: species %d is not in the game", fn, n)
	}
	return sp, nil
}

// speciesFn returns a species, or every species the scope sees.
func (h *Host) speciesFn(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var no, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "no?", &no, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, _, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	if no != nil && no != starlark.None {
		sp, err := h.oneSpecies(fn.Name(), w, no)
		if err != nil {
			return nil, err
		}
		return speciesValue(w, sp), nil
	}
	list, err := h.speciesList(fn.Name(), w, nil)
	if err != nil {
		return nil, err
	}
	out := make([]starlark.Value, len(list))
	for i, sp := range list {
		out[i] = speciesValue(w, sp)
	}
	return starlark.NewList(out), nil
}

// colonies returns the named planets of a species, or of every species the
// scope sees.
func (h *Host) colonies(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, _, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	list, err := h.speciesList(fn.Name(), w, species)
	if err != nil {
		return nil, err
	}
	var out []starlark.Value
	for _, sp := range list {
		for _, np := range sp.Namplas[:sp.NumNamplas] {
			if np.PN == 99 {
				continue
			}
			out = append(out, colonyValue(sp, np))
		}
	}
	return starlark.NewList(out), nil
}

// ships returns the ships of a species, or of every species the scope sees.
func (h *Host) ships(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, _, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	list, err := h.speciesList(fn.Name(), w, species)
	if err != nil {
		return nil, err
	}
	var out []starlark.Value
	for _, sp := range list {
		for _, sh := range sp.Ships[:sp.NumShips] {
			if sh.PN == 99 {
				continue
			}
			out = append(out, h.shipValue(sp, sh))
		}
	}
	return starlark.NewList(out), nil
}

// systems returns every star system. Its coordinates and star are known to
// every species, as in the star list players get; visited says who has
// been there.
func (h *Host) systems(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	if h.species == 0 {
		out := make([]starlark.Value, len(w.Systems))
		for i, s := range w.Systems {
			out[i] = h.systemValue(w, s)
		}
		return starlark.NewList(out), nil
	}
	if h.knowledge == nil {
		return nil, fmt.Errorf("%s: no knowledge provider configured for species scope", fn.Name())
	}
	scans, err := h.knowledge.LatestSystemScans(h.ctx, h.species, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load scans for turn %d: %w", fn.Name(), turn, err)
	}
	scansByCoord := make(map[[3]int]model.SystemScan, len(scans))
	for _, sc := range scans {
		scansByCoord[[3]int{sc.X, sc.Y, sc.Z}] = sc
	}
	whs, err := h.knowledge.LatestWormholeDests(h.ctx, h.species, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load wormholes for turn %d: %w", fn.Name(), turn, err)
	}
	wormholesByCoord := make(map[[3]int]model.WormholeDest, len(whs))
	for _, wh := range whs {
		wormholesByCoord[[3]int{wh.X, wh.Y, wh.Z}] = wh
	}
	out := make([]starlark.Value, len(w.Systems))
	for i, s := range w.Systems {
		coord := [3]int{s.X, s.Y, s.Z}
		sc, hasScan := scansByCoord[coord]
		wh, hasWH := wormholesByCoord[coord]
		out[i] = h.speciesSystemValue(s, sc, hasScan, wh, hasWH)
	}
	return starlark.NewList(out), nil
}

// scan returns the planets of one star system.
func (h *Host) scan(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var x, y, z int
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "x", &x, "y", &y, "z", &z, "species?", &species, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	var sp *model.Species
	switch {
	case species != nil && species != starlark.None:
		if sp, err = h.oneSpecies(fn.Name(), w, species); err != nil {
			return nil, err
		}
	case h.species != 0:
		sp = w.SpeciesByNumber(h.species)
	}
	sys := findSystem(w, x, y, z)
	if sys == nil {
		return nil, fmt.Errorf("%s: there is no star system at %d %d %d", fn.Name(), x, y, z)
	}
	if h.species != 0 {
		if h.knowledge == nil {
			return nil, fmt.Errorf("%s: no knowledge provider configured for species scope", fn.Name())
		}
		ev, ok, err := h.knowledge.LatestSystemScan(h.ctx, h.species, x, y, z, turn)
		if err != nil {
			return nil, fmt.Errorf("%s: load scan for turn %d: %w", fn.Name(), turn, err)
		}
		if !ok {
			return nil, fmt.Errorf("%s: species %d has not scanned the system at %d %d %d", fn.Name(), h.species, x, y, z)
		}
		return speciesScanValue(sys, sp, ev), nil
	}
	scannedTurn := starlark.Value(starlark.None)
	if sp != nil {
		if t, ok := sys.LastScanned(sp.ID); ok {
			scannedTurn = starlark.MakeInt(t)
		}
	}
	return h.scanValue(w, sys, sp, scannedTurn), nil
}

// scans returns the scan of every system a species has scanned: for the
// gamemaster with no species, every system.
func (h *Host) scans(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	var sp *model.Species
	switch {
	case species != nil && species != starlark.None:
		if sp, err = h.oneSpecies(fn.Name(), w, species); err != nil {
			return nil, err
		}
	case h.species != 0:
		sp = w.SpeciesByNumber(h.species)
	}
	if h.species != 0 {
		if h.knowledge == nil {
			return nil, fmt.Errorf("%s: no knowledge provider configured for species scope", fn.Name())
		}
		events, err := h.knowledge.LatestSystemScans(h.ctx, h.species, turn)
		if err != nil {
			return nil, fmt.Errorf("%s: load scans for turn %d: %w", fn.Name(), turn, err)
		}
		out := make([]starlark.Value, 0, len(events))
		for _, ev := range events {
			sys := findSystem(w, ev.X, ev.Y, ev.Z)
			out = append(out, speciesScanValue(sys, sp, ev))
		}
		return starlark.NewList(out), nil
	}
	var out []starlark.Value
	for _, s := range w.Systems {
		scannedTurn := starlark.Value(starlark.None)
		if sp != nil {
			t, ok := s.LastScanned(sp.ID)
			if !ok {
				continue
			}
			scannedTurn = starlark.MakeInt(t)
		}
		out = append(out, h.scanValue(w, s, sp, scannedTurn))
	}
	return starlark.NewList(out), nil
}

// log returns a species' event log for a turn.
func (h *Host) log(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, _, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	var sp *model.Species
	switch {
	case species != nil && species != starlark.None:
		sp, err = h.oneSpecies(fn.Name(), w, species)
		if err != nil {
			return nil, err
		}
	case h.species != 0:
		sp = w.SpeciesByNumber(h.species)
		if sp == nil {
			return nil, fmt.Errorf("%s: species %d is not in the game", fn.Name(), h.species)
		}
	default:
		return nil, fmt.Errorf("%s: species is required in the gamemaster scope", fn.Name())
	}
	return starlark.String(sp.Log), nil
}

// sightings returns the alien colonies and ships visible to a species in
// sectors it occupies, matching reportAliens in internal/engine/report.go.
func (h *Host) sightings(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf); err != nil {
		return nil, err
	}
	w, _, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	var sp *model.Species
	switch {
	case species != nil && species != starlark.None:
		sp, err = h.oneSpecies(fn.Name(), w, species)
		if err != nil {
			return nil, err
		}
	case h.species != 0:
		sp = w.SpeciesByNumber(h.species)
		if sp == nil {
			return nil, fmt.Errorf("%s: species %d is not in the game", fn.Name(), h.species)
		}
	default:
		return nil, fmt.Errorf("%s: species is required in the gamemaster scope", fn.Name())
	}
	return sightingsValue(w, sp), nil
}
