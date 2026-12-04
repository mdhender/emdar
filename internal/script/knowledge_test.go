package script_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
	"github.com/mdhender/emdar/internal/script"
)

func TestMixedTurnColonizationEconEfficiency(t *testing.T) {
	// Species 1 scans (5,5,5) on turn 1 when planet 1 is uncolonized
	// (econ_efficiency = 81). On turn 2, species 1 colonizes planet 1
	// (econ_efficiency = 82) without re-scanning. At as_of=2, named and
	// econ_efficiency must come from species 1's turn-2 colony state (82),
	// while mining_difficulty stays at the turn-1 scan observation (160).
	g := script.Game{ID: 1, Name: "mix", Seed: 42, OpenTurn: 3, HasOpenTurn: true, ReleasedTurn: 2, HasReleasedTurn: true}
	load := func(_ context.Context, turn int) (*model.World, error) {
		w := testWorld(turn)
		far := w.Systems[1] // 5 5 5
		far.Planets[0].MiningDifficulty = 150 + 10*turn
		far.Planets[0].EconEfficiency = 80 + turn
		if turn >= 2 {
			sp1 := w.Species[0]
			sp1.Namplas = append(sp1.Namplas, &model.Nampla{
				Name: "Outpost", X: 5, Y: 5, Z: 5, PN: 1, Status: model.Colony | model.Populated,
			})
			sp1.NumNamplas = len(sp1.Namplas)
			w.Resolve()
		}
		return w, nil
	}
	w1, _ := load(t.Context(), 1)
	kp := &memKnowledge{
		scans: []model.SystemScan{
			scanEventFromSystem(1, 1, 0, w1.Systems[1]),
		},
	}

	h := script.New(g, load, 1)
	h.SetKnowledge(kp)
	var out bytes.Buffer
	h.SetOutput(&out)
	err := h.Run(t.Context(), "mix.star", `
s1 = emdar.scan(5, 5, 5, as_of = 1)
s2 = emdar.scan(5, 5, 5, as_of = 2)
p1 = s1.planets[0]
p2 = s2.planets[0]
print(s1.scanned_turn, p1.mining_difficulty, p1.econ_efficiency, [n.name for n in p1.named])
print(s2.scanned_turn, p2.mining_difficulty, p2.econ_efficiency, [n.name for n in p2.named])
`, nil)
	if err != nil {
		t.Fatalf("script failed: %v", err)
	}
	want := lines(
		`1 160 None []`,
		`1 160 82 ["Outpost"]`,
	)
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestKnowledgeWithinTurnAccuracyWormholeAndLifecycle(t *testing.T) {
	ctx := t.Context()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	g, err := d.CreateGame(ctx, "acc", "", 1001)
	if err != nil {
		t.Fatal(err)
	}

	// Build turn 0 world: home system (1,1,1) with a ship at (5,5,5) (wormhole -> 9,9,9).
	pHome := &model.Planet{
		Orbit: 1, Diameter: 12, Gravity: 100, TemperatureClass: 10, PressureClass: 10,
		MiningDifficulty: 200, EconEfficiency: 100,
		Gas: [4]int{model.N2, model.O2}, GasPercent: [4]int{80, 20},
	}
	sHome := &model.System{X: 1, Y: 1, Z: 1, HomeSystem: true, Planets: []*model.Planet{pHome}}
	pHome.System = sHome

	// (5,5,5) has a planet with MdIncrease = 25 (applied during finish phase)
	// and a natural wormhole to (9,9,9).
	pTarget := &model.Planet{
		Orbit: 1, Diameter: 10, Gravity: 95, TemperatureClass: 12, PressureClass: 9,
		MiningDifficulty: 200, MdIncrease: 25, EconEfficiency: 0,
		Gas: [4]int{model.N2, model.O2}, GasPercent: [4]int{75, 25},
	}
	sTarget := &model.System{
		X: 5, Y: 5, Z: 5, WormHere: true, WormX: 9, WormY: 9, WormZ: 9,
		Planets: []*model.Planet{pTarget},
	}
	pTarget.System = sTarget

	pDest := &model.Planet{
		Orbit: 1, Diameter: 9, Gravity: 85, TemperatureClass: 8, PressureClass: 7,
		MiningDifficulty: 150, EconEfficiency: 0,
		Gas: [4]int{model.CO2}, GasPercent: [4]int{100},
	}
	sDest := &model.System{
		X: 9, Y: 9, Z: 9, WormHere: true, WormX: 5, WormY: 5, WormZ: 5,
		Planets: []*model.Planet{pDest},
	}
	pDest.System = sDest

	sp1 := &model.Species{
		ID: 1, Name: "Alpha", X: 1, Y: 1, Z: 1, PN: 1,
		RequiredGas: model.O2, RequiredGasMin: 10, RequiredGasMax: 30,
		TechLevel:  [6]int{10, 10, 5, 5, 5, 5},
		Namplas:    []*model.Nampla{{Name: "Home", X: 1, Y: 1, Z: 1, PN: 1, Status: model.HomePlanet | model.Populated, MiBase: 1000, MaBase: 500}},
		NumNamplas: 1,
		Ships: []*model.Ship{
			{Name: "Scout", X: 5, Y: 5, Z: 5, PN: 0, Status: model.InDeepSpace, Class: model.TR, Tonnage: 1},
		},
		NumShips: 1,
	}
	sp2 := &model.Species{
		ID: 2, Name: "Beta", X: 9, Y: 9, Z: 9, PN: 1,
		RequiredGas: model.O2, RequiredGasMin: 10, RequiredGasMax: 30,
		TechLevel:  [6]int{10, 10, 5, 5, 5, 5},
		Namplas:    []*model.Nampla{{Name: "Other", X: 9, Y: 9, Z: 9, PN: 1, Status: model.HomePlanet | model.Populated, MiBase: 1000, MaBase: 500}},
		NumNamplas: 1,
	}
	w0 := &model.World{
		Galaxy:  model.Galaxy{TurnNumber: 0, NumSpecies: 2, DNumSpecies: 2, Radius: 15},
		Systems: []*model.System{sHome, sTarget, sDest},
		Species: []*model.Species{sp1, sp2},
	}
	w0.Resolve()
	if err := d.SaveSetup(ctx, g.ID, w0); err != nil {
		t.Fatalf("SaveSetup: %v", err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
		t.Fatal(err)
	}

	// Turn 1: pre-departure SCAN at (5,5,5), then finish applies MdIncrease (+25 -> 225).
	ws1 := d.WorldStore(g.ID, 1)
	eng1 := engine.New(ws1, "acc").WithSeed(1001)
	if err := eng1.RunPhase(ctx, "pre-departure", engine.Orders{
		1: []byte("START PRE-DEPARTURE\n\tSCAN TR1 Scout\nEND\n"),
	}); err != nil {
		t.Fatalf("turn 1 pre-departure: %v", err)
	}
	if err := eng1.RunPhase(ctx, "finish", nil); err != nil {
		t.Fatalf("turn 1 finish: %v", err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}

	// Turn 2: hidden planet mutation on (5,5,5) (simulating another species
	// terraforming/mining it), AND species 1 traverses the wormhole at (5,5,5).
	ws2 := d.WorldStore(g.ID, 2)
	w2, err := ws2.LoadWorld(ctx, "acc")
	if err != nil {
		t.Fatal(err)
	}
	w2.Systems[1].Planets[0].MiningDifficulty = 350
	w2.Systems[1].Planets[0].TemperatureClass = 20
	if err := ws2.IngestWorld(ctx, "acc", w2); err != nil {
		t.Fatal(err)
	}
	eng2 := engine.New(ws2, "acc").WithSeed(1002)
	if err := eng2.RunPhase(ctx, "jump", engine.Orders{
		1: []byte("START JUMPS\n\tWORMHOLE TR1 Scout\nEND\n"),
	}); err != nil {
		t.Fatalf("turn 2 jump: %v", err)
	}
	if err := eng2.RunPhase(ctx, "finish", nil); err != nil {
		t.Fatalf("turn 2 finish: %v", err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 2); err != nil {
		t.Fatal(err)
	}

	// Turn 3 (open, unreleased): species 1 scans (9,9,9) as a candidate.
	// Species scope must NOT see turn 3's candidate observation.
	ws3 := d.WorldStore(g.ID, 3)
	eng3 := engine.New(ws3, "acc").WithSeed(1003)
	if err := eng3.RunPhase(ctx, "pre-departure", engine.Orders{
		1: []byte("START PRE-DEPARTURE\n\tSCAN TR1 Scout\nEND\n"),
	}); err != nil {
		t.Fatalf("turn 3 pre-departure: %v", err)
	}

	gameInfo := script.Game{
		ID: g.ID, Name: g.Name, Seed: g.Seed,
		OpenTurn: 3, HasOpenTurn: true,
		ReleasedTurn: 2, HasReleasedTurn: true,
	}
	load := func(ctx context.Context, turn int) (*model.World, error) {
		return d.WorldStore(g.ID, turn).LoadWorld(ctx, "acc")
	}
	runScript := func(species int, src string) (string, error) {
		h := script.New(gameInfo, load, species)
		h.SetKnowledge(d.KnowledgeStore(g.ID))
		var out bytes.Buffer
		h.SetOutput(&out)
		err := h.Run(ctx, "test.star", src, nil)
		return out.String(), err
	}

	// 1. Within-turn accuracy: turn 1 pre-departure SCAN logged MD 2.00 (200),
	//    while finish raised world_planet.MiningDifficulty to 225.
	got, err := runScript(1, `
sc1 = emdar.scan(5, 5, 5, as_of = 1)
print("sp1_t1", sc1.scanned_turn, sc1.planets[0].mining_difficulty, sc1.planets[0].temperature_class)
log1 = emdar.log(as_of = 1)
print("log_has_200", "2.00" in log1)
`)
	if err != nil {
		t.Fatalf("species 1 turn 1 script: %v", err)
	}
	if want := lines("sp1_t1 1 200 12", "log_has_200 True"); got != want {
		t.Errorf("within-turn accuracy:\ngot:\n%s\nwant:\n%s", got, want)
	}

	// GM scope at turn 1 sees end-of-turn MD 225.
	got, err = runScript(0, `print(emdar.scan(5, 5, 5, as_of = 1).planets[0].mining_difficulty)`)
	if err != nil {
		t.Fatalf("gm turn 1 script: %v", err)
	}
	if want := lines("225"); got != want {
		t.Errorf("gm turn 1 MD: got %q, want %q", got, want)
	}

	// 2. Cross-turn stability & noninterference: hidden turn-2 mutations
	//    (MD=350, TC=20) do not alter species 1's scan or scans at as_of=2.
	got, err = runScript(1, `
sc2 = emdar.scan(5, 5, 5, as_of = 2)
all2 = [x for x in emdar.scans(as_of = 2) if x.x == 5][0]
print(sc2.scanned_turn, sc2.planets[0].mining_difficulty, sc2.planets[0].temperature_class)
print(all2.scanned_turn, all2.planets[0].mining_difficulty, all2.planets[0].temperature_class)
`)
	if err != nil {
		t.Fatalf("species 1 turn 2 script: %v", err)
	}
	if want := lines("1 200 12", "1 200 12"); got != want {
		t.Errorf("cross-turn stability:\ngot:\n%s\nwant:\n%s", got, want)
	}

	// 3. Wormhole secrecy: at as_of=1 (scanned only), (5,5,5) shows wormhole
	//    with None coords; at as_of=2 (after traversal), both (5,5,5) and
	//    (9,9,9) disclose their destination coordinates.
	got, err = runScript(1, `
for turn in [1, 2]:
    sys = {s.x: s for s in emdar.systems(as_of = turn)}
    w5 = None if sys[5].wormhole == None else (sys[5].wormhole.x, sys[5].wormhole.y, sys[5].wormhole.z)
    w9 = None if sys[9].wormhole == None else (sys[9].wormhole.x, sys[9].wormhole.y, sys[9].wormhole.z)
    print(turn, w5, w9)
`)
	if err != nil {
		t.Fatalf("wormhole secrecy script: %v", err)
	}
	if want := lines(
		"1 (None, None, None) None",
		"2 (9, 9, 9) (5, 5, 5)",
	); got != want {
		t.Errorf("wormhole secrecy:\ngot:\n%s\nwant:\n%s", got, want)
	}

	// 4. Candidate isolation: open turn 3 scan of (9,9,9) is not visible to
	//    species 1 (whose default as_of is released turn 2).
	if _, err := runScript(1, `emdar.scan(9, 9, 9)`); err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("unreleased turn 3 scan leaked to species 1: err = %v", err)
	}
	// Species 2 never scanned (5,5,5).
	if _, err := runScript(2, `emdar.scan(5, 5, 5)`); err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("species 1 scan leaked to species 2: err = %v", err)
	}
}
