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

// KnowledgeProvider supplies species-scoped knowledge events (scans,
// wormholes, visits, contacts, alien observations, telescope notices and
// received messages) as
// of a turn without exposing other species' or omniscient world state.
type KnowledgeProvider interface {
	LatestSystemScan(ctx context.Context, speciesNo, x, y, z, turn int) (model.SystemScan, bool, error)
	LatestSystemScans(ctx context.Context, speciesNo, turn int) ([]model.SystemScan, error)
	LatestWormholeDests(ctx context.Context, speciesNo, turn int) ([]model.WormholeDest, error)
	SystemVisits(ctx context.Context, speciesNo, turn int) ([]model.SystemVisit, error)
	SpeciesContacts(ctx context.Context, speciesNo, turn int) ([]model.SpeciesContact, error)
	AlienObservations(ctx context.Context, speciesNo, turn int, src model.ObservationSource) ([]model.AlienColonySeen, []model.AlienShipSeen, error)
	TelescopeNotices(ctx context.Context, speciesNo, turn int) ([]model.TelescopeNotice, error)
	MessagesReceived(ctx context.Context, speciesNo, turn int) ([]model.MessageReceived, error)
}

// SpeciesReader is everything a species scope may read (#22): the species'
// own view of the world as of a turn (model.World.SpeciesView) and its
// knowledge events. A species-scope host holds only a SpeciesReader, so it
// has no way to load the whole world.
type SpeciesReader interface {
	KnowledgeProvider
	SpeciesView(ctx context.Context, speciesNo, turn int) (*model.World, error)
}

// Host runs scripts against one game under a fixed scope: the gamemaster
// (species 0), who sees everything, or one species, which sees only its own
// species, colonies and ships, and the systems it has scanned, and only as
// of released turns.
type Host struct {
	game      Game
	load      Loader            // the gamemaster's world loader; nil in a species scope
	knowledge KnowledgeProvider // the gamemaster's knowledge reads
	reader    SpeciesReader     // a species scope's only source; nil for the gamemaster
	species   int
	out       io.Writer
	maxSteps  uint64

	ctx    context.Context
	worlds map[int]*model.World
}

// NewGamemaster returns a host for game in the gamemaster scope, which reads
// the whole world through load and any species' knowledge through kp.
func NewGamemaster(game Game, load Loader, kp KnowledgeProvider) *Host {
	return &Host{game: game, load: load, knowledge: kp, out: os.Stdout, maxSteps: DefaultMaxSteps}
}

// NewSpecies returns a host for game in species' scope, which reads only
// through r: the species' own view and its knowledge events.
func NewSpecies(game Game, r SpeciesReader, species int) *Host {
	return &Host{game: game, reader: r, species: species, out: os.Stdout, maxSteps: DefaultMaxSteps}
}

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
		"game":              h.gameValue(),
		"scope":             h.scopeValue(),
		"args":              starlark.Tuple(argv),
		"turns":             starlark.NewBuiltin("emdar.turns", h.turns),
		"species":           starlark.NewBuiltin("emdar.species", h.speciesFn),
		"colonies":          starlark.NewBuiltin("emdar.colonies", h.colonies),
		"ships":             starlark.NewBuiltin("emdar.ships", h.ships),
		"systems":           starlark.NewBuiltin("emdar.systems", h.systems),
		"scan":              starlark.NewBuiltin("emdar.scan", h.scan),
		"scans":             starlark.NewBuiltin("emdar.scans", h.scans),
		"log":               starlark.NewBuiltin("emdar.log", h.log),
		"sightings":         starlark.NewBuiltin("emdar.sightings", h.sightings),
		"telescope":         starlark.NewBuiltin("emdar.telescope", h.telescope),
		"telescope_notices": starlark.NewBuiltin("emdar.telescope_notices", h.telescopeNotices),
		"messages":          starlark.NewBuiltin("emdar.messages", h.messages),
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
	var w *model.World
	var err error
	if h.reader != nil {
		w, err = h.reader.SpeciesView(h.ctx, h.species, turn)
		if err == nil && w == nil {
			err = fmt.Errorf("species %d is not in the game", h.species)
		}
	} else {
		w, err = h.load(h.ctx, turn)
	}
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
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	var list []*model.Species
	if no != nil && no != starlark.None {
		sp, err := h.oneSpecies(fn.Name(), w, no)
		if err != nil {
			return nil, err
		}
		list = []*model.Species{sp}
	} else if list, err = h.speciesList(fn.Name(), w, nil); err != nil {
		return nil, err
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	out := make([]starlark.Value, len(list))
	for i, sp := range list {
		contacts, err := kp.SpeciesContacts(h.ctx, sp.ID, turn)
		if err != nil {
			return nil, fmt.Errorf("%s: load contacts of species %d for turn %d: %w", fn.Name(), sp.ID, turn, err)
		}
		out[i] = speciesValue(sp, contacts)
	}
	if no != nil && no != starlark.None {
		return out[0], nil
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
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "as_of?", &asOf, "species?", &species); err != nil {
		return nil, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	viewer := h.species
	if species != nil && species != starlark.None {
		sp, err := h.oneSpecies(fn.Name(), w, species)
		if err != nil {
			return nil, err
		}
		viewer = sp.ID
	}
	if viewer == 0 {
		out := make([]starlark.Value, len(w.Systems))
		for i, s := range w.Systems {
			out[i] = systemValue(w, s)
		}
		return starlark.NewList(out), nil
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	scans, err := kp.LatestSystemScans(h.ctx, viewer, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load scans for turn %d: %w", fn.Name(), turn, err)
	}
	scansByCoord := make(map[[3]int]model.SystemScan, len(scans))
	for _, sc := range scans {
		scansByCoord[[3]int{sc.X, sc.Y, sc.Z}] = sc
	}
	whs, err := kp.LatestWormholeDests(h.ctx, viewer, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load wormholes for turn %d: %w", fn.Name(), turn, err)
	}
	wormholesByCoord := make(map[[3]int]model.WormholeDest, len(whs))
	for _, wh := range whs {
		wormholesByCoord[[3]int{wh.X, wh.Y, wh.Z}] = wh
	}
	visits, err := kp.SystemVisits(h.ctx, viewer, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load visits for turn %d: %w", fn.Name(), turn, err)
	}
	visitsByCoord := make(map[[3]int]model.SystemVisit, len(visits))
	for _, v := range visits {
		visitsByCoord[[3]int{v.X, v.Y, v.Z}] = v
	}
	out := make([]starlark.Value, len(w.Systems))
	for i, s := range w.Systems {
		coord := [3]int{s.X, s.Y, s.Z}
		sc, hasScan := scansByCoord[coord]
		wh, hasWH := wormholesByCoord[coord]
		v, visited := visitsByCoord[coord]
		out[i] = speciesSystemValue(s, sc, hasScan, wh, hasWH, v, visited)
	}
	return starlark.NewList(out), nil
}

// knowledgeFor returns the knowledge-event provider, which every read of what
// a species has scanned, visited or met, or learned of wormholes, goes
// through.
func (h *Host) knowledgeFor(fn string) (KnowledgeProvider, error) {
	if h.reader != nil {
		return h.reader, nil
	}
	if h.knowledge == nil {
		return nil, fmt.Errorf("%s: no knowledge provider configured", fn)
	}
	return h.knowledge, nil
}

// scanSpecies resolves the species of a scan or scans call and whether the
// call returns that species' recorded observations. A species scope always
// does; the gamemaster does when observed is true, which needs a species.
func (h *Host) scanSpecies(fn string, w *model.World, species starlark.Value, observed bool) (*model.Species, bool, error) {
	var sp *model.Species
	switch {
	case species != nil && species != starlark.None:
		var err error
		if sp, err = h.oneSpecies(fn, w, species); err != nil {
			return nil, false, err
		}
	case h.species != 0:
		sp = w.SpeciesByNumber(h.species)
	}
	if h.species != 0 {
		return sp, true, nil
	}
	if observed && sp == nil {
		return nil, false, fmt.Errorf("%s: observed = True needs a species", fn)
	}
	return sp, observed, nil
}

// scan returns the planets of one star system: as the species recorded them
// at its last scan in a species scope or with observed = True, and as they
// stand as of the turn otherwise.
func (h *Host) scan(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var x, y, z int
	var species, asOf starlark.Value
	var observed bool
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "x", &x, "y", &y, "z", &z, "species?", &species, "as_of?", &asOf, "observed?", &observed); err != nil {
		return nil, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	sp, observed, err := h.scanSpecies(fn.Name(), w, species, observed)
	if err != nil {
		return nil, err
	}
	sys := findSystem(w, x, y, z)
	if sys == nil {
		return nil, fmt.Errorf("%s: there is no star system at %d %d %d", fn.Name(), x, y, z)
	}
	if sp == nil {
		return h.scanValue(w, sys, nil, starlark.None), nil
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	ev, ok, err := kp.LatestSystemScan(h.ctx, sp.ID, x, y, z, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load scan for turn %d: %w", fn.Name(), turn, err)
	}
	if observed {
		if !ok {
			return nil, fmt.Errorf("%s: species %d has not scanned the system at %d %d %d", fn.Name(), sp.ID, x, y, z)
		}
		return speciesScanValue(sys, sp, ev), nil
	}
	scannedTurn := starlark.Value(starlark.None)
	if ok {
		scannedTurn = starlark.MakeInt(ev.Turn)
	}
	return h.scanValue(w, sys, sp, scannedTurn), nil
}

// scans returns the scan of every system a species has scanned, as scan
// returns them; for the gamemaster with no species, every system.
func (h *Host) scans(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	var species, asOf starlark.Value
	var observed bool
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf, "observed?", &observed); err != nil {
		return nil, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return nil, err
	}
	sp, observed, err := h.scanSpecies(fn.Name(), w, species, observed)
	if err != nil {
		return nil, err
	}
	if sp == nil {
		out := make([]starlark.Value, len(w.Systems))
		for i, s := range w.Systems {
			out[i] = h.scanValue(w, s, nil, starlark.None)
		}
		return starlark.NewList(out), nil
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	events, err := kp.LatestSystemScans(h.ctx, sp.ID, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load scans for turn %d: %w", fn.Name(), turn, err)
	}
	out := make([]starlark.Value, 0, len(events))
	for _, ev := range events {
		sys := findSystem(w, ev.X, ev.Y, ev.Z)
		if sys == nil {
			return nil, fmt.Errorf("%s: species %d scanned %d %d %d, which is not a star system", fn.Name(), sp.ID, ev.X, ev.Y, ev.Z)
		}
		if observed {
			out = append(out, speciesScanValue(sys, sp, ev))
		} else {
			out = append(out, h.scanValue(w, sys, sp, starlark.MakeInt(ev.Turn)))
		}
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

// sightings returns the alien colonies and ships a species saw at the end of
// a turn in the sectors it occupied: its report's "Aliens at" sections.
func (h *Host) sightings(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	return h.alienObservations(fn, args, kwargs, model.ObservedInSector)
}

// telescope returns what a species' TELESCOPE orders observed in a turn.
func (h *Host) telescope(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	return h.alienObservations(fn, args, kwargs, model.ObservedByTelescope)
}

// alienObservations returns a species' alien observations of one turn by
// src, grouped by sector. An alien's species number shows in a species
// scope only once the species has met it.
func (h *Host) alienObservations(fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple, src model.ObservationSource) (starlark.Value, error) {
	sp, turn, err := h.observer(fn, args, kwargs)
	if err != nil {
		return nil, err
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	cols, ships, err := kp.AlienObservations(h.ctx, sp, turn, src)
	if err != nil {
		return nil, fmt.Errorf("%s: load observations of turn %d: %w", fn.Name(), turn, err)
	}
	met, err := h.metBy(fn, kp, sp, turn)
	if err != nil {
		return nil, err
	}
	return observationsValue(cols, ships, met), nil
}

// metBy returns whether the scope may see a species' number in what sp
// learned in turn: always for the gamemaster, and in a species scope only
// once sp has met that species as of turn.
func (h *Host) metBy(fn *starlark.Builtin, kp KnowledgeProvider, sp, turn int) (func(int) bool, error) {
	if h.species == 0 {
		return func(int) bool { return true }, nil
	}
	contacts, err := kp.SpeciesContacts(h.ctx, sp, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load contacts for turn %d: %w", fn.Name(), turn, err)
	}
	known := map[int]bool{}
	for _, c := range contacts {
		known[c.ContactID] = true
	}
	return func(n int) bool { return known[n] }, nil
}

// messages returns the messages a species received in a turn. The sender's
// species number shows in a species scope only once the species has met it.
func (h *Host) messages(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	sp, turn, err := h.observer(fn, args, kwargs)
	if err != nil {
		return nil, err
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	msgs, err := kp.MessagesReceived(h.ctx, sp, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load messages of turn %d: %w", fn.Name(), turn, err)
	}
	met, err := h.metBy(fn, kp, sp, turn)
	if err != nil {
		return nil, err
	}
	out := make([]starlark.Value, len(msgs))
	for i, m := range msgs {
		sender := starlark.Value(starlark.None)
		if met(m.SenderID) {
			sender = starlark.MakeInt(m.SenderID)
		}
		out[i] = newStruct(starlark.StringDict{
			"sender":      sender,
			"sender_name": starlark.String(m.SenderName),
			"text":        starlark.String(m.Text),
		})
	}
	return starlark.NewList(out), nil
}

// telescopeNotices returns the telescope detection notices a species was
// given in a turn.
func (h *Host) telescopeNotices(_ *starlark.Thread, fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	sp, turn, err := h.observer(fn, args, kwargs)
	if err != nil {
		return nil, err
	}
	kp, err := h.knowledgeFor(fn.Name())
	if err != nil {
		return nil, err
	}
	notices, err := kp.TelescopeNotices(h.ctx, sp, turn)
	if err != nil {
		return nil, fmt.Errorf("%s: load notices of turn %d: %w", fn.Name(), turn, err)
	}
	out := make([]starlark.Value, len(notices))
	for i, n := range notices {
		out[i] = newStruct(starlark.StringDict{
			"ship": starlark.String(n.ShipName),
			"x":    starlark.MakeInt(n.X), "y": starlark.MakeInt(n.Y), "z": starlark.MakeInt(n.Z),
		})
	}
	return starlark.NewList(out), nil
}

// observer resolves the species and turn of a call taking species and
// as_of: the scope's species by default, and required in the gamemaster
// scope.
func (h *Host) observer(fn *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (int, int, error) {
	var species, asOf starlark.Value
	if err := starlark.UnpackArgs(fn.Name(), args, kwargs, "species?", &species, "as_of?", &asOf); err != nil {
		return 0, 0, err
	}
	w, turn, err := h.world(fn.Name(), asOf)
	if err != nil {
		return 0, 0, err
	}
	switch {
	case species != nil && species != starlark.None:
		sp, err := h.oneSpecies(fn.Name(), w, species)
		if err != nil {
			return 0, 0, err
		}
		return sp.ID, turn, nil
	case h.species != 0:
		if w.SpeciesByNumber(h.species) == nil {
			return 0, 0, fmt.Errorf("%s: species %d is not in the game", fn.Name(), h.species)
		}
		return h.species, turn, nil
	}
	return 0, 0, fmt.Errorf("%s: species is required in the gamemaster scope", fn.Name())
}
