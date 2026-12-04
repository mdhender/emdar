package script_test

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
	"github.com/mdhender/emdar/internal/script"
)

// testWorld returns a two-species world as of turn: the mining difficulty
// of the planet at 5 5 5 #2 is 100 plus turn, so a script can tell turns
// apart.
func testWorld(turn int) *model.World {
	planet := func(orbit, md int, gases ...int) *model.Planet {
		p := &model.Planet{Orbit: orbit, Diameter: 10, Gravity: 100, TemperatureClass: 10, PressureClass: 10,
			MiningDifficulty: md, EconEfficiency: 100}
		for i := 0; i+1 < len(gases); i += 2 {
			p.Gas[i/2], p.GasPercent[i/2] = gases[i], gases[i+1]
		}
		return p
	}
	home1 := &model.System{X: 1, Y: 1, Z: 1, HomeSystem: true, Planets: []*model.Planet{
		planet(1, 200, model.N2, 80, model.O2, 20), planet(2, 300, model.NH3, 100)}}
	far := &model.System{X: 5, Y: 5, Z: 5, Planets: []*model.Planet{
		planet(1, 150, model.N2, 100), planet(2, 100+turn, model.N2, 70, model.O2, 30)}}
	home2 := &model.System{X: 9, Y: 9, Z: 9, HomeSystem: true, Planets: []*model.Planet{
		planet(1, 200, model.N2, 80, model.O2, 20)}}
	for _, s := range []*model.System{home1, far, home2} {
		for _, p := range s.Planets {
			p.System = s
		}
	}
	model.SetSpeciesBit(&home1.VisitedBy, 1)
	model.SetSpeciesBit(&far.VisitedBy, 1)
	model.SetSpeciesBit(&home2.VisitedBy, 2)

	sp1 := &model.Species{ID: 1, Name: "One", X: 1, Y: 1, Z: 1, PN: 1, RequiredGas: model.O2, RequiredGasMin: 10, RequiredGasMax: 30,
		TechLevel: [6]int{10 + turn, 10, 1, 2, 3, 1}, EconUnits: 500, HpOriginalBase: 1600, AutoOrders: true,
		Log: []byte(fmt.Sprintf("turn %d log for One\n", turn))}
	sp1.PoisonGas[0] = model.NH3
	sp1.Namplas = []*model.Nampla{
		{Name: "Home", X: 1, Y: 1, Z: 1, PN: 1, Status: model.HomePlanet | model.Populated, MiBase: 1000, MaBase: 500, PopUnits: 1500, Shipyards: 1, UseOnAmbush: 25},
		{Name: "Pit", X: 5, Y: 5, Z: 5, PN: 2, Status: model.Colony | model.Populated | model.MiningColony, MiBase: 50},
	}
	sp1.Namplas[0].ItemQuantity[model.CU] = 7
	sp1.NumNamplas = len(sp1.Namplas)
	hauler := &model.Ship{Name: "Hauler", X: 1, Y: 1, Z: 1, PN: 1, Status: model.InOrbit, Class: model.TR, Tonnage: 10,
		LoadingPoint: 9999, UnloadingPoint: 1, DestX: 5, DestY: 5, DestZ: 5}
	hauler.ItemQuantity[model.CU] = 20
	sp1.Ships = []*model.Ship{hauler, {Name: "Gone", PN: 99}}
	sp1.NumShips = len(sp1.Ships)

	sp2 := &model.Species{ID: 2, Name: "Two", X: 9, Y: 9, Z: 9, PN: 1, RequiredGas: model.O2, RequiredGasMin: 10, RequiredGasMax: 30,
		TechLevel: [6]int{10, 10, 1, 1, 1, 1}}
	if turn > 0 {
		sp2.Log = []byte(fmt.Sprintf("turn %d log for Two\n", turn))
	}
	sp2.Namplas = []*model.Nampla{{Name: "Other", X: 9, Y: 9, Z: 9, PN: 1, Status: model.HomePlanet | model.Populated, MiBase: 900, MaBase: 400}}
	sp2.NumNamplas = 1

	w := &model.World{Systems: []*model.System{home1, far, home2}, Species: []*model.Species{sp1, sp2}}
	w.Resolve()
	return w
}

// game is a game with turns 0 to 2 released and turn 3 open.
var game = script.Game{ID: 7, Name: "test", Seed: 42, OpenTurn: 3, HasOpenTurn: true, ReleasedTurn: 2, HasReleasedTurn: true}

// newHost builds a host as emdar script does: the gamemaster loads the
// world; a species reads only through a SpeciesReader. A kp that is not
// already one (memKnowledge) is wrapped with a view projected from load.
func newHost(g script.Game, load script.Loader, species int, kp script.KnowledgeProvider) *script.Host {
	if kp == nil {
		kp = &memKnowledge{}
	}
	if species == 0 {
		return script.NewGamemaster(g, load, kp)
	}
	if r, ok := kp.(script.SpeciesReader); ok {
		return script.NewSpecies(g, r, species)
	}
	return script.NewSpecies(g, viewReader{kp, load}, species)
}

// viewReader is a SpeciesReader over an in-memory loader and knowledge.
type viewReader struct {
	script.KnowledgeProvider
	load script.Loader
}

func (r viewReader) SpeciesView(ctx context.Context, speciesNo, turn int) (*model.World, error) {
	w, err := r.load(ctx, turn)
	if err != nil {
		return nil, err
	}
	return w.SpeciesView(speciesNo), nil
}

// memKnowledge is an in-memory KnowledgeProvider for unit tests.
type memKnowledge struct {
	scans     []model.SystemScan
	wormholes []model.WormholeDest
	visits    []model.SystemVisit
	contacts  []model.SpeciesContact
	colonies  []model.AlienColonySeen
	ships     []model.AlienShipSeen
	notices   []model.TelescopeNotice
	messages  []model.MessageReceived
}

func (k *memKnowledge) AlienObservations(_ context.Context, speciesNo, turn int, src model.ObservationSource) ([]model.AlienColonySeen, []model.AlienShipSeen, error) {
	var cols []model.AlienColonySeen
	var ships []model.AlienShipSeen
	for _, c := range k.colonies {
		if c.SpeciesID == speciesNo && c.Turn == turn && c.Source == src {
			cols = append(cols, c)
		}
	}
	for _, sh := range k.ships {
		if sh.SpeciesID == speciesNo && sh.Turn == turn && sh.Source == src {
			ships = append(ships, sh)
		}
	}
	return cols, ships, nil
}

func (k *memKnowledge) TelescopeNotices(_ context.Context, speciesNo, turn int) ([]model.TelescopeNotice, error) {
	var out []model.TelescopeNotice
	for _, n := range k.notices {
		if n.SpeciesID == speciesNo && n.Turn == turn {
			out = append(out, n)
		}
	}
	return out, nil
}

func (k *memKnowledge) MessagesReceived(_ context.Context, speciesNo, turn int) ([]model.MessageReceived, error) {
	var out []model.MessageReceived
	for _, m := range k.messages {
		if m.SpeciesID == speciesNo && m.Turn == turn {
			out = append(out, m)
		}
	}
	return out, nil
}

func (k *memKnowledge) SpeciesContacts(_ context.Context, speciesNo, turn int) ([]model.SpeciesContact, error) {
	var out []model.SpeciesContact
	for _, c := range k.contacts {
		if c.SpeciesID == speciesNo && c.Turn <= turn {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b model.SpeciesContact) int { return a.ContactID - b.ContactID })
	return out, nil
}

// contactsFromWorld returns a turn-0 contact event for every Contact bit in w.
func contactsFromWorld(w *model.World) []model.SpeciesContact {
	var out []model.SpeciesContact
	for _, sp := range w.Species {
		for _, other := range w.Species {
			if model.ContactBit(sp.Contact, other.ID-1) {
				out = append(out, model.SpeciesContact{SpeciesID: sp.ID, ContactID: other.ID, Seq: len(out), Source: model.ContactSector, ContactName: other.Name})
			}
		}
	}
	return out
}

func (k *memKnowledge) SystemVisits(_ context.Context, speciesNo, turn int) ([]model.SystemVisit, error) {
	var out []model.SystemVisit
	for _, v := range k.visits {
		if v.SpeciesID == speciesNo && v.Turn <= turn {
			out = append(out, v)
		}
	}
	return out, nil
}

// visitsFromWorld returns a turn-0 visit event for every VisitedBy bit in w.
func visitsFromWorld(w *model.World) []model.SystemVisit {
	var out []model.SystemVisit
	for _, s := range w.Systems {
		for _, sp := range w.Species {
			if model.ContactBit(s.VisitedBy, sp.ID-1) {
				out = append(out, model.SystemVisit{SpeciesID: sp.ID, X: s.X, Y: s.Y, Z: s.Z, Seq: len(out), Source: model.VisitSetup})
			}
		}
	}
	return out
}

func (k *memKnowledge) LatestSystemScan(_ context.Context, speciesNo, x, y, z, turn int) (model.SystemScan, bool, error) {
	var best model.SystemScan
	found := false
	for _, sc := range k.scans {
		if sc.SpeciesID != speciesNo || sc.X != x || sc.Y != y || sc.Z != z || sc.Turn > turn {
			continue
		}
		if !found || sc.Turn > best.Turn || (sc.Turn == best.Turn && sc.Seq > best.Seq) {
			best = sc
			found = true
		}
	}
	return best, found, nil
}

func (k *memKnowledge) LatestSystemScans(_ context.Context, speciesNo, turn int) ([]model.SystemScan, error) {
	byCoord := map[[3]int]model.SystemScan{}
	for _, sc := range k.scans {
		if sc.SpeciesID != speciesNo || sc.Turn > turn {
			continue
		}
		coord := [3]int{sc.X, sc.Y, sc.Z}
		if cur, ok := byCoord[coord]; !ok || sc.Turn > cur.Turn || (sc.Turn == cur.Turn && sc.Seq > cur.Seq) {
			byCoord[coord] = sc
		}
	}
	out := make([]model.SystemScan, 0, len(byCoord))
	for _, sc := range byCoord {
		out = append(out, sc)
	}
	slices.SortFunc(out, func(a, b model.SystemScan) int {
		if a.X != b.X {
			return a.X - b.X
		}
		if a.Y != b.Y {
			return a.Y - b.Y
		}
		return a.Z - b.Z
	})
	return out, nil
}

func (k *memKnowledge) LatestWormholeDests(_ context.Context, speciesNo, turn int) ([]model.WormholeDest, error) {
	byCoord := map[[3]int]model.WormholeDest{}
	for _, wh := range k.wormholes {
		if wh.SpeciesID != speciesNo || wh.Turn > turn {
			continue
		}
		coord := [3]int{wh.X, wh.Y, wh.Z}
		if cur, ok := byCoord[coord]; !ok || wh.Turn > cur.Turn || (wh.Turn == cur.Turn && wh.Seq > cur.Seq) {
			byCoord[coord] = wh
		}
	}
	out := make([]model.WormholeDest, 0, len(byCoord))
	for _, wh := range byCoord {
		out = append(out, wh)
	}
	slices.SortFunc(out, func(a, b model.WormholeDest) int {
		if a.X != b.X {
			return a.X - b.X
		}
		if a.Y != b.Y {
			return a.Y - b.Y
		}
		return a.Z - b.Z
	})
	return out, nil
}

func scanEventFromSystem(speciesNo, turn, seq int, s *model.System) model.SystemScan {
	ev := model.SystemScan{
		SpeciesID:  speciesNo,
		X:          s.X,
		Y:          s.Y,
		Z:          s.Z,
		Turn:       turn,
		Seq:        seq,
		NumPlanets: len(s.Planets),
		WormHere:   s.WormHere,
		Planets:    make([]model.PlanetScan, len(s.Planets)),
	}
	for i, p := range s.Planets {
		ev.Planets[i] = model.PlanetScan{
			Orbit:            p.Orbit,
			Diameter:         p.Diameter,
			Gravity:          p.Gravity,
			TemperatureClass: p.TemperatureClass,
			PressureClass:    p.PressureClass,
			MiningDifficulty: p.MiningDifficulty,
			Gas:              p.Gas,
			GasPercent:       p.GasPercent,
		}
	}
	return ev
}

// testKnowledge returns the turn-0 scan observations matching testWorld(0).
func testKnowledge() *memKnowledge {
	w0 := testWorld(0)
	return &memKnowledge{
		scans: []model.SystemScan{
			scanEventFromSystem(1, 0, 0, w0.Systems[0]),
			scanEventFromSystem(1, 0, 1, w0.Systems[1]),
			scanEventFromSystem(2, 0, 2, w0.Systems[2]),
		},
		visits:   visitsFromWorld(w0),
		contacts: contactsFromWorld(w0),
	}
}

// run runs src in the given scope and returns what it printed, or the error.
func run(t *testing.T, species int, src string, args ...string) (string, error) {
	t.Helper()
	loads := map[int]int{}
	load := func(_ context.Context, turn int) (*model.World, error) {
		loads[turn]++
		if loads[turn] > 1 {
			t.Errorf("turn %d loaded %d times", turn, loads[turn])
		}
		return testWorld(turn), nil
	}
	h := newHost(game, load, species, testKnowledge())
	var out bytes.Buffer
	h.SetOutput(&out)
	err := h.Run(t.Context(), "test.star", src, args)
	return out.String(), err
}

func mustRun(t *testing.T, species int, src string, args ...string) string {
	t.Helper()
	out, err := run(t, species, src, args...)
	if err != nil {
		t.Fatalf("script failed: %v", err)
	}
	return out
}

func lines(s ...string) string { return strings.Join(s, "\n") + "\n" }

func TestGameTurnsAndArgs(t *testing.T) {
	got := mustRun(t, 0, `
print(emdar.game.name, emdar.game.seed, emdar.game.open_turn, emdar.game.released_turn, emdar.scope)
print([(t.turn, t.released) for t in emdar.turns()])
print(emdar.args)
`, "a", "b")
	want := lines(`test 42 3 2 None`, `[(0, True), (1, True), (2, True), (3, False)]`, `("a", "b")`)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	got = mustRun(t, 1, `print(emdar.scope, emdar.game.seed, [t.turn for t in emdar.turns()])`)
	if want := lines(`1 None [0, 1, 2]`); got != want {
		t.Errorf("species scope: got %q, want %q", got, want)
	}
}

func TestAsOf(t *testing.T) {
	src := `
def md(as_of = None):
    return emdar.scan(5, 5, 5, as_of = as_of).planets[1].mining_difficulty
print(md(), md(0), md(3), emdar.species(1).tech.mi, emdar.species(1, as_of = 1).tech.mi)
`
	if got, want := mustRun(t, 0, src), lines(`102 100 103 12 11`); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// A species reads released turns only.
	_, err := run(t, 1, `emdar.species(as_of = 3)`)
	if err == nil || !strings.Contains(err.Error(), "as_of 3 is not a turn this scope may read (0 to 2)") {
		t.Errorf("species reading the open turn: err = %v", err)
	}
	_, err = run(t, 0, `emdar.colonies(as_of = 4)`)
	if err == nil || !strings.Contains(err.Error(), "as_of 4 is not a turn") {
		t.Errorf("gamemaster reading past the open turn: err = %v", err)
	}
}

func TestSpecies(t *testing.T) {
	got := mustRun(t, 0, `
sp = emdar.species(1)
sp2 = emdar.species(2)
print(sp.no, sp.name, sp.home.name, sp.home.x, sp.tech.mi, sp.tech.ls, sp.econ_units, sp.hp_original_base, sp.auto_orders)
print(sp.required_gas.gas, sp.required_gas.min, sp.required_gas.max, sp.poison_gases)
print(sp.colonies, sp.ships, sp2.hp_original_base, sp2.auto_orders, [s.name for s in emdar.species()])
`)
	want := lines(`1 One Home 1 12 3 500 1600 True`, `O2 10 30 ["NH3"]`, `2 1 0 False ["One", "Two"]`)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestColonies(t *testing.T) {
	w := testWorld(2)
	sp := w.Species[0]
	home := engine.PlanetEconomy(sp, sp.Namplas[0])
	pit := engine.PlanetEconomy(sp, sp.Namplas[1])

	got := mustRun(t, 0, `
for c in emdar.colonies(1):
    print(c.name, c.kind, c.populated, c.x, c.pn, c.mi_base, c.ambush, c.items, c.economy.spendable, c.economy.colony_eus)
print([c.name for c in emdar.colonies()])
`)
	want := lines(
		fmt.Sprintf(`Home home True 1 1 1000 25 {"CU": 7} %d 0`, home.Spendable),
		fmt.Sprintf(`Pit mining True 5 2 50 0 {} %d %d`, pit.Spendable, pit.ColonyEUs),
		`["Home", "Pit", "Other"]`)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if home.Spendable == 0 || pit.ColonyEUs == 0 {
		t.Errorf("test world produces nothing: home %+v, pit %+v", home, pit)
	}
}

func TestShips(t *testing.T) {
	got := mustRun(t, 0, `
for s in emdar.ships(1):
    print(s.designation, s.ship_class, s.tonnage, s.status, s.cargo, s.cargo_room, s.loading_point, s.unloading_point, s.dest.x)
`)
	// A TR10 carries (10 + 10/2) * 10 = 150; 20 CUs take 20 of it.
	if want := lines(`TR10 Hauler TR 10 in orbit {"CU": 20} 130 Home Pit 5`); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLostShipCoordinates(t *testing.T) {
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		sp := w.Species[0]
		sp.Ships = append(sp.Ships,
			&model.Ship{Name: "Fled", X: 5, Y: 5, Z: 5, PN: 2, Status: model.JumpedInCombat, Class: model.TR, Tonnage: 2},
			&model.Ship{Name: "Mishap", X: 9, Y: 9, Z: 9, PN: 1, Status: model.ForcedJump, Class: model.TR, Tonnage: 1},
		)
		sp.NumShips = len(sp.Ships)
		return w, nil
	}
	runWith := func(species int, src string) string {
		t.Helper()
		h := newHost(game, load, species, nil)
		var out bytes.Buffer
		h.SetOutput(&out)
		if err := h.Run(t.Context(), "test.star", src, nil); err != nil {
			t.Fatalf("script failed: %v", err)
		}
		return out.String()
	}

	src := `print([(s.name, s.status, s.x, s.y, s.z, s.pn) for s in emdar.ships(1)])`
	if got, want := runWith(0, src), lines(`[("Hauler", "in orbit", 1, 1, 1, 1), ("Fled", "jumped in combat", 5, 5, 5, 2), ("Mishap", "forced jump", 9, 9, 9, 1)]`); got != want {
		t.Errorf("gamemaster scope:\ngot  %q\nwant %q", got, want)
	}
	if got, want := runWith(1, src), lines(`[("Hauler", "in orbit", 1, 1, 1, 1), ("Fled", "jumped in combat", None, None, None, None), ("Mishap", "forced jump", None, None, None, None)]`); got != want {
		t.Errorf("species scope:\ngot  %q\nwant %q", got, want)
	}
}

func TestScans(t *testing.T) {
	got := mustRun(t, 0, `
s = emdar.scan(1, 1, 1, species = 1)
print(s.star != "", [(p.pn, p.lsn, p.mining_difficulty) for p in s.planets])
print([(g.gas, g.percent) for g in s.planets[0].gases], [(n.species, n.name, n.kind) for n in s.planets[0].named])
print(emdar.scan(1, 1, 1).planets[0].lsn)
print([(x.x, x.y, x.z) for x in emdar.scans(1)], len(emdar.scans()))
`)
	// Planet 2 has NH3, poisonous to species 1, and lacks its O2.
	w := testWorld(2)
	lsn := engine.LifeSupportNeeded(w.Species[0], w.Species[0].HomePlanet(), w.Systems[0].Planets[1])
	want := lines(
		fmt.Sprintf(`True [(1, 0, 200), (2, %d, 300)]`, lsn),
		`[("N2", 80), ("O2", 20)] [(1, "Home", "home")]`,
		`None`,
		`[(1, 1, 1), (5, 5, 5)] 3`)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if lsn == 0 {
		t.Error("test world: planet 2 needs no life support")
	}
}

func TestSpeciesScope(t *testing.T) {
	// Gamemaster sees home_system and planets for all systems.
	gm := mustRun(t, 0, `print([(s.x, s.home_system, s.planets) for s in emdar.systems()])`)
	if want := lines(`[(1, True, 2), (5, False, 2), (9, True, 1)]`); gm != want {
		t.Errorf("gamemaster systems: got %q, want %q", gm, want)
	}

	// A species sees itself, the systems it visited, and its own colonies.
	got := mustRun(t, 1, `
print([s.no for s in emdar.species()], [c.name for c in emdar.colonies()], len(emdar.ships()))
print([(s.x, s.visited, s.visited_by, s.home_system, s.planets) for s in emdar.systems()])
print([(x.x, x.planets[0].lsn) for x in emdar.scans()])
`)
	want := lines(`[1] ["Home", "Pit"] 1`, `[(1, True, None, None, 2), (5, True, None, None, 2), (9, False, None, None, None)]`, `[(1, 0), (5, 3)]`)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	for _, src := range []string{`emdar.species(2)`, `emdar.colonies(2)`, `emdar.ships(species = 2)`, `emdar.scans(2)`} {
		if _, err := run(t, 1, src); err == nil || !strings.Contains(err.Error(), "not visible to species 1") {
			t.Errorf("%s: err = %v", src, err)
		}
	}
	if _, err := run(t, 1, `emdar.scan(9, 9, 9)`); err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("scan of an unscanned system: err = %v", err)
	}
	// Another species' colony on a scanned planet is not shown.
	got = mustRun(t, 2, `print(emdar.scan(9, 9, 9).planets[0].named[0].name)`)
	if got != lines("Other") {
		t.Errorf("species 2 own colony: got %q", got)
	}
}

func TestVisitedWithoutScan(t *testing.T) {
	// Marking a system visited (e.g. via the VISITED order or passing through)
	// must not unlock emdar.scan, emdar.scans, or wormhole coordinates.
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		home2 := w.Systems[2] // 9 9 9: scanned by species 2 only
		home2.WormHere, home2.WormX, home2.WormY, home2.WormZ = true, 1, 1, 1
		model.SetSpeciesBit(&home2.VisitedBy, 1)
		return w, nil
	}
	w0, _ := load(t.Context(), 0)
	kp := &memKnowledge{
		scans: []model.SystemScan{
			scanEventFromSystem(1, 0, 0, w0.Systems[0]),
			scanEventFromSystem(1, 0, 1, w0.Systems[1]),
			scanEventFromSystem(2, 0, 2, w0.Systems[2]),
		},
		visits: visitsFromWorld(w0),
	}
	runWith := func(species int, src string) (string, error) {
		h := newHost(game, load, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		err := h.Run(t.Context(), "test.star", src, nil)
		return out.String(), err
	}

	got, err := runWith(1, `
s = [s for s in emdar.systems() if s.x == 9][0]
print(s.visited, s.planets, s.wormhole, [(x.x, x.y, x.z) for x in emdar.scans()])
`)
	if err != nil {
		t.Fatalf("species 1 systems/scans failed: %v", err)
	}
	if want := lines(`True None None [(1, 1, 1), (5, 5, 5)]`); got != want {
		t.Errorf("species 1 visited-only system: got %q, want %q", got, want)
	}
	if _, err := runWith(1, `emdar.scan(9, 9, 9)`); err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("species 1 scanning visited-only system: err = %v", err)
	}

	// Species 2 actually scanned 9 9 9 (without traversing its wormhole), so it
	// sees the planet count, a wormhole terminus with unknown destination, and the scan.
	got, err = runWith(2, `
s = [s for s in emdar.systems() if s.x == 9][0]
print(s.visited, s.planets, (s.wormhole.x, s.wormhole.y, s.wormhole.z), len(emdar.scans()))
`)
	if err != nil {
		t.Fatalf("species 2 systems/scans failed: %v", err)
	}
	if want := lines(`True 1 (None, None, None) 1`); got != want {
		t.Errorf("species 2 scanned system: got %q, want %q", got, want)
	}
}

func TestVisitedTurn(t *testing.T) {
	// visited and visited_turn come from the species' visit events, as of
	// the turn read: species 1 reached 5 5 5 on turn 2, not before.
	kp := testKnowledge()
	kp.visits = []model.SystemVisit{
		{SpeciesID: 1, X: 1, Y: 1, Z: 1, Turn: 0, Source: model.VisitSetup},
		{SpeciesID: 1, X: 5, Y: 5, Z: 5, Turn: 2, Source: model.VisitJump},
		{SpeciesID: 2, X: 9, Y: 9, Z: 9, Turn: 0, Source: model.VisitSetup},
	}
	runWith := func(species int, src string) string {
		t.Helper()
		h := newHost(game, func(_ context.Context, turn int) (*model.World, error) { return testWorld(turn), nil }, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		if err := h.Run(t.Context(), "test.star", src, nil); err != nil {
			t.Fatalf("species %d failed: %v", species, err)
		}
		return out.String()
	}
	src := `
for t in (1, 2):
    print([(s.x, s.visited, s.visited_turn) for s in emdar.systems(as_of = t)])
`
	want := lines("[(1, True, 0), (5, False, None), (9, False, None)]", "[(1, True, 0), (5, True, 2), (9, False, None)]")
	if got := runWith(1, src); got != want {
		t.Errorf("species 1: got %q, want %q", got, want)
	}
	gm := strings.ReplaceAll(src, "emdar.systems(as_of = t)", "emdar.systems(as_of = t, species = 1)")
	if got := runWith(0, gm); got != want {
		t.Errorf("gm systems(species = 1): got %q, want %q", got, want)
	}
	if got := runWith(0, `print(emdar.systems()[0].visited_turn)`); got != lines("None") {
		t.Errorf("gm visited_turn: got %q, want None", got)
	}
}

func TestWormholeDestinationMasking(t *testing.T) {
	// Scanning a wormhole terminus reveals its presence (x/y/z = None) without
	// leaking destination coordinates until the species traverses the wormhole.
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		home1 := w.Systems[0] // 1 1 1: scanned by species 1
		far := w.Systems[1]   // 5 5 5: scanned by species 1
		home2 := w.Systems[2] // 9 9 9: not scanned by species 1
		home1.WormHere, home1.WormX, home1.WormY, home1.WormZ = true, 9, 9, 9
		far.WormHere, far.WormX, far.WormY, far.WormZ = true, 1, 1, 1
		home2.WormHere, home2.WormX, home2.WormY, home2.WormZ = true, 1, 1, 1
		return w, nil
	}
	w0, _ := load(t.Context(), 0)
	kp := &memKnowledge{
		scans: []model.SystemScan{
			scanEventFromSystem(1, 0, 0, w0.Systems[0]),
			scanEventFromSystem(1, 0, 1, w0.Systems[1]),
			scanEventFromSystem(2, 0, 2, w0.Systems[2]),
		},
		wormholes: []model.WormholeDest{
			{SpeciesID: 1, X: 5, Y: 5, Z: 5, Turn: 0, Seq: 0, DestX: 1, DestY: 1, DestZ: 1},
		},
		visits: visitsFromWorld(w0),
	}
	runWith := func(species int, src string) string {
		t.Helper()
		h := newHost(game, load, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		if err := h.Run(t.Context(), "test.star", src, nil); err != nil {
			t.Fatalf("species %d failed: %v", species, err)
		}
		return out.String()
	}

	got := runWith(1, `
for s in emdar.systems():
    w = None if s.wormhole == None else (s.wormhole.x, s.wormhole.y, s.wormhole.z)
    print(s.x, w)
`)
	if want := lines("1 (None, None, None)", "5 (1, 1, 1)", "9 None"); got != want {
		t.Errorf("species 1 wormholes: got %q, want %q", got, want)
	}

	got = runWith(0, `
for s in emdar.systems():
    w = None if s.wormhole == None else (s.wormhole.x, s.wormhole.y, s.wormhole.z)
    print(s.x, w)
`)
	if want := lines("1 (9, 9, 9)", "5 (1, 1, 1)", "9 (1, 1, 1)"); got != want {
		t.Errorf("gm wormholes: got %q, want %q", got, want)
	}

	// The gamemaster can read the systems as species 1 sees them.
	got = runWith(0, `
for s in emdar.systems(species = 1):
    w = None if s.wormhole == None else (s.wormhole.x, s.wormhole.y, s.wormhole.z)
    print(s.x, w, s.planets, s.visited, s.visited_by)
`)
	if want := lines("1 (None, None, None) 2 True None", "5 (1, 1, 1) 2 True None", "9 None None False None"); got != want {
		t.Errorf("gm systems(species = 1): got %q, want %q", got, want)
	}
}

func TestStaleScan(t *testing.T) {
	// Planet data in species scope must come from the turn the species last
	// scanned the system (<= as_of), not from as_of itself.
	g := script.Game{ID: 1, Name: "demo", Seed: 42, OpenTurn: 4, HasOpenTurn: true, ReleasedTurn: 3, HasReleasedTurn: true}
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		far := w.Systems[1] // 5 5 5
		far.Planets[0].MiningDifficulty = 150 + 10*turn
		far.Planets[0].EconEfficiency = 80 + turn
		far.Planets[1].EconEfficiency = 90 + turn
		return w, nil
	}
	w0, _ := load(t.Context(), 0)
	w1, _ := load(t.Context(), 1)
	w3, _ := load(t.Context(), 3)
	kp := &memKnowledge{
		scans: []model.SystemScan{
			scanEventFromSystem(1, 0, 0, w0.Systems[0]),
			scanEventFromSystem(1, 1, 0, w1.Systems[1]),
			scanEventFromSystem(1, 3, 0, w3.Systems[1]),
		},
	}
	var loadedTurns []int
	countingLoad := func(ctx context.Context, turn int) (*model.World, error) {
		loadedTurns = append(loadedTurns, turn)
		return load(ctx, turn)
	}
	runWith := func(species int, src string) (string, error) {
		loadedTurns = nil
		h := newHost(g, countingLoad, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		err := h.Run(t.Context(), "test.star", src, nil)
		return out.String(), err
	}

	// Turn 0: species 1 has not scanned 5 5 5 yet.
	if _, err := runWith(1, `emdar.scan(5, 5, 5, as_of = 0)`); err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("turn 0 unscanned: err = %v", err)
	}

	// Turn 2: species 1 last scanned 5 5 5 on turn 1, so both emdar.scan and
	// emdar.scans must return turn 1's planet values (MD 160 on planet 1, None
	// for EE on uncolonized planet 1) and join econ_efficiency on colonized
	// planet 2 from as_of = 2 (EE 92), without loading historical turn 1.
	got, err := runWith(1, `
sc = emdar.scan(5, 5, 5, as_of = 2)
all = [x for x in emdar.scans(as_of = 2) if x.x == 5][0]
print(sc.scanned_turn, sc.planets[0].mining_difficulty, sc.planets[0].econ_efficiency, sc.planets[1].econ_efficiency)
print(all.scanned_turn, all.planets[0].mining_difficulty, all.planets[0].econ_efficiency, all.planets[1].econ_efficiency)
`)
	if err != nil {
		t.Fatalf("turn 2 species scan failed: %v", err)
	}
	if want := lines("1 160 None 92", "1 160 None 92"); got != want {
		t.Errorf("turn 2 species scan: got %q, want %q", got, want)
	}
	if !slices.Equal(loadedTurns, []int{2}) {
		t.Errorf("species scope loaded historical turns %v, want only [2]", loadedTurns)
	}

	// Turn 3: species 1 re-scanned 5 5 5 on turn 3, so it sees turn 3's values.
	got, err = runWith(1, `
sc = emdar.scan(5, 5, 5, as_of = 3)
print(sc.scanned_turn, sc.planets[0].mining_difficulty, sc.planets[0].econ_efficiency, sc.planets[1].econ_efficiency)
`)
	if err != nil {
		t.Fatalf("turn 3 species scan failed: %v", err)
	}
	if want := lines("3 180 None 93"); got != want {
		t.Errorf("turn 3 species scan: got %q, want %q", got, want)
	}

	// Gamemaster sees the true as_of turn 2 planet state, plus scanned_turn when species is given.
	got, err = runWith(0, `
gm = emdar.scan(5, 5, 5, as_of = 2)
sp = emdar.scan(5, 5, 5, species = 1, as_of = 2)
print(gm.scanned_turn, gm.planets[0].mining_difficulty, gm.planets[0].econ_efficiency)
print(sp.scanned_turn, sp.planets[0].mining_difficulty, sp.planets[0].econ_efficiency)
`)
	if err != nil {
		t.Fatalf("turn 2 gm scan failed: %v", err)
	}
	if want := lines("None 170 82", "1 170 82"); got != want {
		t.Errorf("turn 2 gm scan: got %q, want %q", got, want)
	}

	// With observed = True the gamemaster reads species 1's recorded scan,
	// exactly as species 1's scope does.
	got, err = runWith(0, `
sc = emdar.scan(5, 5, 5, species = 1, as_of = 2, observed = True)
all = [x for x in emdar.scans(species = 1, as_of = 2, observed = True) if x.x == 5][0]
gm = [x for x in emdar.scans(species = 1, as_of = 2) if x.x == 5][0]
print(sc.scanned_turn, sc.planets[0].mining_difficulty, sc.planets[0].econ_efficiency, sc.planets[1].econ_efficiency)
print(all.scanned_turn, all.planets[0].mining_difficulty, all.planets[0].econ_efficiency, all.planets[1].econ_efficiency)
print(gm.scanned_turn, gm.planets[0].mining_difficulty)
`)
	if err != nil {
		t.Fatalf("turn 2 gm observed scan failed: %v", err)
	}
	if want := lines("1 160 None 92", "1 160 None 92", "1 170"); got != want {
		t.Errorf("turn 2 gm observed scan: got %q, want %q", got, want)
	}
	if _, err := runWith(0, `emdar.scan(5, 5, 5, as_of = 0, species = 1, observed = True)`); err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("gm observed scan of an unscanned system: err = %v", err)
	}
	if _, err := runWith(0, `emdar.scans(observed = True)`); err == nil || !strings.Contains(err.Error(), "needs a species") {
		t.Errorf("gm observed scans without a species: err = %v", err)
	}
}

func TestScanEconEfficiencyMasking(t *testing.T) {
	// In species scope, econ_efficiency is shown only on planets where the
	// species has a populated colony, not on unpopulated, uncolonized, or
	// alien-colonized planets.
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		// Add an unpopulated named planet for species 1 on home1 planet 2,
		// and let species 1 scan home2 (which has species 2's populated colony).
		sp1 := w.Species[0]
		sp1.Namplas = append(sp1.Namplas, &model.Nampla{
			Name: "Claim", X: 1, Y: 1, Z: 1, PN: 2, Status: model.Colony,
		})
		sp1.NumNamplas = len(sp1.Namplas)
		w.Systems[0].Planets[1].EconEfficiency = 77
		w.Systems[2].Planets[0].EconEfficiency = 88
		return w, nil
	}
	w0, _ := load(t.Context(), 0)
	kp := &memKnowledge{
		scans: []model.SystemScan{
			scanEventFromSystem(1, 0, 0, w0.Systems[0]),
			scanEventFromSystem(1, 0, 1, w0.Systems[1]),
			scanEventFromSystem(1, 0, 2, w0.Systems[2]),
		},
	}
	runWith := func(species int, src string) string {
		t.Helper()
		h := newHost(game, load, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		if err := h.Run(t.Context(), "test.star", src, nil); err != nil {
			t.Fatalf("species %d failed: %v", species, err)
		}
		return out.String()
	}

	// Species 1: home1 pn 1 (populated) -> 100; home1 pn 2 (unpopulated claim) -> None;
	// far pn 1 (uncolonized) -> None; far pn 2 (populated Pit) -> 100;
	// home2 pn 1 (species 2 colony) -> None.
	got := runWith(1, `
print([p.econ_efficiency for p in emdar.scan(1, 1, 1).planets])
print([p.econ_efficiency for p in emdar.scan(5, 5, 5).planets])
print([p.econ_efficiency for p in emdar.scan(9, 9, 9).planets])
`)
	if want := lines("[100, None]", "[None, 100]", "[None]"); got != want {
		t.Errorf("species 1 econ_efficiency: got %q, want %q", got, want)
	}

	// Gamemaster sees econ_efficiency on every planet.
	got = runWith(0, `
print([p.econ_efficiency for p in emdar.scan(1, 1, 1).planets])
print([p.econ_efficiency for p in emdar.scan(5, 5, 5).planets])
print([p.econ_efficiency for p in emdar.scan(9, 9, 9).planets])
`)
	if want := lines("[100, 77]", "[100, 100]", "[88]"); got != want {
		t.Errorf("gm econ_efficiency: got %q, want %q", got, want)
	}
}

func TestLog(t *testing.T) {
	// Gamemaster scope reads any species' log for any readable turn (including open turn).
	got := mustRun(t, 0, `
print(repr(emdar.log(1)))
print(repr(emdar.log(1, as_of = 0)))
print(repr(emdar.log(1, as_of = 3)))
print(repr(emdar.log(2, as_of = 0)))
print(repr(emdar.log(2, as_of = 1)))
`)
	want := lines(
		`"turn 2 log for One\n"`,
		`"turn 0 log for One\n"`,
		`"turn 3 log for One\n"`,
		`""`,
		`"turn 1 log for Two\n"`,
	)
	if got != want {
		t.Errorf("gm log:\ngot\n%s\nwant\n%s", got, want)
	}
	if _, err := run(t, 0, `emdar.log()`); err == nil || !strings.Contains(err.Error(), "species is required in the gamemaster scope") {
		t.Errorf("gm log without species: err = %v", err)
	}
	if _, err := run(t, 0, `emdar.log(5)`); err == nil || !strings.Contains(err.Error(), "species 5 is not in the game") {
		t.Errorf("gm log for unknown species: err = %v", err)
	}

	// Species scope defaults to its own species and reads released turns only.
	got = mustRun(t, 1, `
print(repr(emdar.log()))
print(repr(emdar.log(as_of = 0)))
print(repr(emdar.log(1, as_of = 1)))
`)
	want = lines(
		`"turn 2 log for One\n"`,
		`"turn 0 log for One\n"`,
		`"turn 1 log for One\n"`,
	)
	if got != want {
		t.Errorf("species 1 log:\ngot\n%s\nwant\n%s", got, want)
	}
	if _, err := run(t, 1, `emdar.log(2)`); err == nil || !strings.Contains(err.Error(), "not visible to species 1") {
		t.Errorf("species 1 reading species 2 log: err = %v", err)
	}
	if _, err := run(t, 1, `emdar.log(as_of = 3)`); err == nil || !strings.Contains(err.Error(), "as_of 3 is not a turn this scope may read") {
		t.Errorf("species 1 reading open turn log: err = %v", err)
	}
}

func TestContactsMetTurn(t *testing.T) {
	// contacts come from the species' contact events as of the turn read,
	// with the turn of first contact; an ally shows only once it is met.
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		w.Species = append(w.Species, &model.Species{ID: 3, Name: "Three"})
		model.SetSpeciesBit(&w.Species[0].Ally, 3)
		return w, nil
	}
	kp := &memKnowledge{contacts: []model.SpeciesContact{
		{SpeciesID: 1, ContactID: 2, Turn: 1, Source: model.ContactSector},
		{SpeciesID: 1, ContactID: 3, Turn: 2, Source: model.ContactCombat},
	}}
	src := `
for t in (0, 1, 2):
    sp = emdar.species(1, as_of = t)
    print([(c.no, c.met_turn) for c in sp.contacts], [a.no for a in sp.allies])
`
	want := lines("[] []", "[(2, 1)] []", "[(2, 1), (3, 2)] [3]")
	for _, species := range []int{1, 0} {
		h := newHost(game, load, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		if err := h.Run(t.Context(), "test.star", src, nil); err != nil {
			t.Fatalf("scope %d: %v", species, err)
		}
		if got := out.String(); got != want {
			t.Errorf("scope %d: got %q, want %q", species, got, want)
		}
	}
}

func TestDiplomacyLists(t *testing.T) {
	// Allies and enemies are only exposed when the species has also met them
	// (matching printContactList in internal/engine/report.go).
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		sp3 := &model.Species{ID: 3, Name: "Three"}
		sp4 := &model.Species{ID: 4, Name: "Four"}
		w.Species = append(w.Species, sp3, sp4)
		sp1 := w.Species[0]
		model.SetSpeciesBit(&sp1.Contact, 2)
		model.SetSpeciesBit(&sp1.Contact, 3)
		model.SetSpeciesBit(&sp1.Ally, 2)
		model.SetSpeciesBit(&sp1.Enemy, 3)
		// Species 4 is not in Contact; setting Ally/Enemy must not leak it.
		model.SetSpeciesBit(&sp1.Ally, 4)
		model.SetSpeciesBit(&sp1.Enemy, 4)
		return w, nil
	}
	w0, _ := load(t.Context(), 0)
	kp := &memKnowledge{contacts: contactsFromWorld(w0)}
	runWith := func(species int, src string) string {
		t.Helper()
		h := newHost(game, load, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		if err := h.Run(t.Context(), "test.star", src, nil); err != nil {
			t.Fatalf("species %d failed: %v", species, err)
		}
		return out.String()
	}

	src := `
sp = emdar.species(1)
print([(c.no, c.name) for c in sp.contacts])
print([(a.no, a.name) for a in sp.allies])
print([(e.no, e.name) for e in sp.enemies])
`
	want := lines(`[(2, "Two"), (3, "Three")]`, `[(2, "Two")]`, `[(3, "Three")]`)
	if got := runWith(1, src); got != want {
		t.Errorf("species 1 scope:\ngot\n%s\nwant\n%s", got, want)
	}
	if got := runWith(0, src); got != want {
		t.Errorf("gm scope:\ngot\n%s\nwant\n%s", got, want)
	}

	// A species with no contacts gets empty lists.
	if got, want := runWith(2, `sp = emdar.species(2); print(sp.contacts, sp.allies, sp.enemies)`), lines("[] [] []"); got != want {
		t.Errorf("species 2 empty diplomacy: got %q, want %q", got, want)
	}
}

func TestSightings(t *testing.T) {
	// Sightings and telescope results come from the observation events of
	// the turn read. An alien's species number shows in a species scope
	// only once the species has met it; a distorted ship shows its
	// distorted number in every scope.
	sector, telescope := model.ObservedInSector, model.ObservedByTelescope
	kp := &memKnowledge{
		colonies: []model.AlienColonySeen{
			{SpeciesID: 1, Turn: 2, Seq: 0, Source: sector, X: 5, Y: 5, Z: 5, PN: 1, AlienID: 2, AlienName: "Two",
				Name: "Outpost", Kind: "colony", EconBase: 7, HasEconBase: true},
			{SpeciesID: 1, Turn: 2, Seq: 1, Source: sector, X: 5, Y: 5, Z: 5, PN: 2, AlienID: 2, AlienName: "Two",
				Name: "Bunker", Kind: "colony", EconBase: 20, HasEconBase: true, Shared: true, PDs: 4, Shipyards: 1, Hidden: true},
			{SpeciesID: 1, Turn: 2, Seq: 4, Source: telescope, X: 9, Y: 9, Z: 9, PN: 1, AlienID: 2, AlienName: "Two",
				Name: "Other", Kind: "home", EconBase: 130, HasEconBase: true},
			{SpeciesID: 1, Turn: 1, Seq: 0, Source: sector, X: 5, Y: 5, Z: 5, PN: 1, AlienID: 2, AlienName: "Two",
				Name: "Earlier", Kind: "colony"},
		},
		ships: []model.AlienShipSeen{
			{SpeciesID: 1, Turn: 2, Seq: 2, Source: sector, X: 5, Y: 5, Z: 5, AlienID: 2, AlienName: "Two", Name: "Scout",
				Designation: "CS Scout (A3,O1)", Class: model.CS, Tonnage: 6, Status: model.InOrbit, PN: 1, Age: 3, AgeKnown: true},
			{SpeciesID: 1, Turn: 2, Seq: 3, Source: sector, X: 5, Y: 5, Z: 5, AlienID: 2, Distorted: true, DistortedNo: 54,
				Designation: "TR4 ??? (D)", Class: model.TR, Tonnage: 4, ShipType: model.SubLight, Status: model.InDeepSpace, Age: 5},
			{SpeciesID: 1, Turn: 2, Seq: 5, Source: telescope, X: 9, Y: 9, Z: 9, AlienID: 2, AlienName: "Two", Name: "Eye",
				Designation: "BAS Eye (A2,O1,30000 tons)", Class: model.BA, Tonnage: 3, ShipType: model.Starbase, Status: model.InOrbit,
				PN: 1, Age: 2, AgeKnown: true, GTs: 6},
		},
		notices: []model.TelescopeNotice{{SpeciesID: 1, Turn: 2, ShipName: "CS Scout", X: 9, Y: 9, Z: 9}},
	}
	runWith := func(species int, kp *memKnowledge, src string) (string, error) {
		h := newHost(game, func(_ context.Context, turn int) (*model.World, error) { return testWorld(turn), nil }, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		err := h.Run(t.Context(), "test.star", src, nil)
		return out.String(), err
	}

	src := `
s = emdar.sightings()
print([(x.x, x.y, x.z) for x in s])
sec = s[0]
print([(c.species, c.species_name, c.name, c.pn, c.kind, c.econ_base, c.pds, c.shipyards, c.hidden) for c in sec.colonies])
print([(sh.species, sh.species_name, sh.distorted, sh.name, sh.designation, sh.sublight, sh.pn, sh.status, sh.age, sh.gts) for sh in sec.ships])
print([[c.name for c in x.colonies] for x in emdar.sightings(as_of = 1)])
t = emdar.telescope()[0]
print((t.x, t.y, t.z), [(c.species, c.name, c.kind, c.econ_base, c.pds, c.hidden) for c in t.colonies], [(sh.name, sh.designation, sh.gts) for sh in t.ships])
print([(n.ship, n.x, n.y, n.z) for n in emdar.telescope_notices()], emdar.telescope_notices(as_of = 1))
`
	unmet := lines(
		`[(5, 5, 5)]`,
		`[(None, "Two", "Outpost", 1, "colony", 7, None, None, False), (None, "Two", "Bunker", 2, "colony", 20, 4, 1, True)]`,
		`[(None, "Two", False, "Scout", "CS Scout", False, 1, "in orbit", 3, None), (54, None, True, None, "TR4 ???", None, 0, "deep space", None, None)]`,
		`[["Earlier"]]`,
		`(9, 9, 9) [(None, "Other", "home", 130, None, None)] [("Eye", "BAS Eye", 6)]`,
		`[("CS Scout", 9, 9, 9)] []`,
	)
	if got, err := runWith(1, kp, src); err != nil || got != unmet {
		t.Errorf("species 1, species 2 not met: err %v\ngot\n%s\nwant\n%s", err, got, unmet)
	}

	// Once met (as of the turn read), the alien's number shows.
	metKP := *kp
	metKP.contacts = []model.SpeciesContact{{SpeciesID: 1, ContactID: 2, Turn: 2, Source: model.ContactSector}}
	met := strings.ReplaceAll(unmet, "(None, ", "(2, ")
	if got, err := runWith(1, &metKP, src); err != nil || got != met {
		t.Errorf("species 1, species 2 met: err %v\ngot\n%s\nwant\n%s", err, got, met)
	}

	// The gamemaster sees real numbers for a species named explicitly.
	gm := strings.ReplaceAll(src, "()", "(1)")
	gm = strings.ReplaceAll(gm, "(as_of = 1)", "(1, as_of = 1)")
	if got, err := runWith(0, kp, gm); err != nil || got != met {
		t.Errorf("gm for species 1: err %v\ngot\n%s\nwant\n%s", err, got, met)
	}
	for _, call := range []string{"emdar.sightings()", "emdar.telescope()", "emdar.telescope_notices()"} {
		if _, err := runWith(0, kp, call); err == nil || !strings.Contains(err.Error(), "species is required in the gamemaster scope") {
			t.Errorf("gm %s without species: err = %v", call, err)
		}
	}
	if _, err := runWith(1, kp, `emdar.sightings(2)`); err == nil || !strings.Contains(err.Error(), "not visible to species 1") {
		t.Errorf("species 1 reading species 2 sightings: err = %v", err)
	}
}

func TestMessages(t *testing.T) {
	// Received messages come from the message events of the turn read. The
	// sender's species number shows in a species scope only once the
	// species has met it.
	kp := &memKnowledge{messages: []model.MessageReceived{
		{SpeciesID: 1, Turn: 2, Seq: 0, SenderID: 2, SenderName: "Two", Text: "Hello,\n  world.\n"},
		{SpeciesID: 1, Turn: 2, Seq: 1, SenderID: 2, SenderName: "Two"},
		{SpeciesID: 1, Turn: 1, Seq: 0, SenderID: 2, SenderName: "Two", Text: "Earlier\n"},
		{SpeciesID: 2, Turn: 2, Seq: 0, SenderID: 1, SenderName: "One", Text: "Not yours\n"},
	}}
	runWith := func(species int, kp *memKnowledge, src string) (string, error) {
		h := newHost(game, func(_ context.Context, turn int) (*model.World, error) { return testWorld(turn), nil }, species, kp)
		var out bytes.Buffer
		h.SetOutput(&out)
		err := h.Run(t.Context(), "test.star", src, nil)
		return out.String(), err
	}

	src := `
print([(m.sender, m.sender_name, m.text) for m in emdar.messages()])
print([m.text for m in emdar.messages(as_of = 1)])
`
	unmet := lines(
		`[(None, "Two", "Hello,\n  world.\n"), (None, "Two", "")]`,
		`["Earlier\n"]`,
	)
	if got, err := runWith(1, kp, src); err != nil || got != unmet {
		t.Errorf("species 1, species 2 not met: err %v\ngot\n%s\nwant\n%s", err, got, unmet)
	}

	metKP := *kp
	metKP.contacts = []model.SpeciesContact{{SpeciesID: 1, ContactID: 2, Turn: 2, Source: model.ContactSector}}
	met := strings.ReplaceAll(unmet, "(None, ", "(2, ")
	if got, err := runWith(1, &metKP, src); err != nil || got != met {
		t.Errorf("species 1, species 2 met: err %v\ngot\n%s\nwant\n%s", err, got, met)
	}

	gm := strings.ReplaceAll(src, "()", "(1)")
	gm = strings.ReplaceAll(gm, "(as_of = 1)", "(1, as_of = 1)")
	if got, err := runWith(0, kp, gm); err != nil || got != met {
		t.Errorf("gm for species 1: err %v\ngot\n%s\nwant\n%s", err, got, met)
	}
	if _, err := runWith(0, kp, `emdar.messages()`); err == nil || !strings.Contains(err.Error(), "species is required in the gamemaster scope") {
		t.Errorf("gm emdar.messages() without species: err = %v", err)
	}
	if _, err := runWith(1, kp, `emdar.messages(2)`); err == nil || !strings.Contains(err.Error(), "not visible to species 1") {
		t.Errorf("species 1 reading species 2 messages: err = %v", err)
	}
}

func TestErrorsAndSandbox(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{`emdar.scan(0, 0, 0)`, "no star system at 0 0 0"},
		{`emdar.species(5)`, "species 5 is not in the game"},
		{`emdar.species("x")`, "species:"},
		{`load("other.star", "x")`, "load not implemented"},
		{`emdar.game.name = "x"`, "can't assign"},
	} {
		if _, err := run(t, 0, tc.src); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.src, err, tc.want)
		}
	}

	h := newHost(game, func(context.Context, int) (*model.World, error) { return testWorld(0), nil }, 0, nil)
	h.SetOutput(&bytes.Buffer{})
	h.SetMaxSteps(1000)
	err := h.Run(t.Context(), "loop.star", "while True:\n    pass\n", nil)
	if err == nil || !strings.Contains(err.Error(), "too many steps") {
		t.Errorf("runaway script: err = %v", err)
	}
}
