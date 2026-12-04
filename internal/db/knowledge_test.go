package db_test

import (
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/model"
)

func knowledgeTestWorld() *model.World {
	p1 := &model.Planet{
		Orbit: 1, Diameter: 12, Gravity: 100, TemperatureClass: 10, PressureClass: 10,
		MiningDifficulty: 200, EconEfficiency: 100,
		Gas: [4]int{model.N2, model.O2}, GasPercent: [4]int{80, 20},
	}
	p2 := &model.Planet{
		Orbit: 2, Diameter: 8, Gravity: 75, TemperatureClass: 15, PressureClass: 5,
		MiningDifficulty: 150, EconEfficiency: 0,
		Gas: [4]int{model.CO2}, GasPercent: [4]int{100},
	}
	s1 := &model.System{X: 1, Y: 1, Z: 1, HomeSystem: true, Planets: []*model.Planet{p1, p2}}
	p1.System, p2.System = s1, s1

	p3 := &model.Planet{
		Orbit: 1, Diameter: 10, Gravity: 90, TemperatureClass: 12, PressureClass: 8,
		MiningDifficulty: 180, EconEfficiency: 0,
		Gas: [4]int{model.CH4}, GasPercent: [4]int{100},
	}
	s2 := &model.System{
		X: 5, Y: 5, Z: 5, WormHere: true, WormX: 1, WormY: 1, WormZ: 1,
		Planets: []*model.Planet{p3},
	}
	p3.System = s2

	sp1 := &model.Species{
		ID: 1, Name: "One", X: 1, Y: 1, Z: 1, PN: 1,
		Namplas:    []*model.Nampla{{Name: "Home1", X: 1, Y: 1, Z: 1, PN: 1, Status: model.HomePlanet | model.Populated}},
		NumNamplas: 1,
	}
	sp2 := &model.Species{
		ID: 2, Name: "Two", X: 5, Y: 5, Z: 5, PN: 1,
		Namplas:    []*model.Nampla{{Name: "Home2", X: 5, Y: 5, Z: 5, PN: 1, Status: model.HomePlanet | model.Populated}},
		NumNamplas: 1,
	}

	w := &model.World{
		Galaxy:  model.Galaxy{TurnNumber: 0, NumSpecies: 2, DNumSpecies: 2, Radius: 10},
		Systems: []*model.System{s1, s2},
		Species: []*model.Species{sp1, sp2},
		SystemScans: []model.SystemScan{
			{
				SpeciesID: 1, X: 1, Y: 1, Z: 1, Turn: 0, Seq: 0, NumPlanets: 2, WormHere: false,
				Planets: []model.PlanetScan{
					{Orbit: 1, Diameter: 12, Gravity: 100, TemperatureClass: 10, PressureClass: 10, MiningDifficulty: 200,
						Gas: [4]int{model.N2, model.O2}, GasPercent: [4]int{80, 20}},
					{Orbit: 2, Diameter: 8, Gravity: 75, TemperatureClass: 15, PressureClass: 5, MiningDifficulty: 150,
						Gas: [4]int{model.CO2}, GasPercent: [4]int{100}},
				},
			},
		},
	}
	w.Resolve()
	return w
}

func TestKnowledgeRoundTripAndQueries(t *testing.T) {
	ctx := t.Context()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	g, err := d.CreateGame(ctx, "know", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	w0 := knowledgeTestWorld()
	if err := d.SaveSetup(ctx, g.ID, w0); err != nil {
		t.Fatalf("SaveSetup: %v", err)
	}

	// LoadWorld for turn 0 restores SystemScans verbatim.
	gotW0, err := d.WorldStore(g.ID, 0).LoadWorld(ctx, "")
	if err != nil {
		t.Fatalf("LoadWorld(0): %v", err)
	}
	if len(gotW0.SystemScans) != 1 || len(gotW0.SystemScans[0].Planets) != 2 {
		t.Fatalf("turn 0 SystemScans = %+v", gotW0.SystemScans)
	}
	if gotW0.SystemScans[0].Planets[0].Gas[1] != model.O2 || gotW0.SystemScans[0].Planets[0].GasPercent[1] != 20 {
		t.Errorf("turn 0 gas round-trip = %+v", gotW0.SystemScans[0].Planets[0])
	}

	// Species 2 must not see species 1's scan.
	if _, ok, err := d.LatestSystemScan(ctx, g.ID, 2, 1, 1, 1, 0); err != nil || ok {
		t.Errorf("species 2 saw species 1 scan: ok=%v err=%v", ok, err)
	}

	if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
		t.Fatal(err)
	}

	// Turn 1: species 1 scans (5,5,5) twice in the same turn (seq 0 then seq 1)
	// with different observed MDs, and traverses the wormhole.
	w1, err := d.WorldStore(g.ID, 1).LoadWorld(ctx, "")
	if err != nil {
		t.Fatalf("LoadWorld(1): %v", err)
	}
	if len(w1.SystemScans) != 0 || len(w1.WormholeDests) != 0 {
		t.Fatalf("new turn 1 should start with empty knowledge slices, got scans=%d wh=%d",
			len(w1.SystemScans), len(w1.WormholeDests))
	}
	w1.SystemScans = []model.SystemScan{
		{
			SpeciesID: 1, X: 5, Y: 5, Z: 5, Turn: 1, Seq: 0, NumPlanets: 1, WormHere: true,
			Planets: []model.PlanetScan{{Orbit: 1, Diameter: 10, Gravity: 90, TemperatureClass: 12, PressureClass: 8, MiningDifficulty: 180,
				Gas: [4]int{model.CH4}, GasPercent: [4]int{100}}},
		},
		{
			SpeciesID: 1, X: 5, Y: 5, Z: 5, Turn: 1, Seq: 1, NumPlanets: 1, WormHere: true,
			Planets: []model.PlanetScan{{Orbit: 1, Diameter: 10, Gravity: 90, TemperatureClass: 11, PressureClass: 8, MiningDifficulty: 195,
				Gas: [4]int{model.O2}, GasPercent: [4]int{25}}},
		},
	}
	w1.WormholeDests = []model.WormholeDest{
		{SpeciesID: 1, X: 5, Y: 5, Z: 5, Turn: 1, Seq: 0, DestX: 1, DestY: 1, DestZ: 1},
	}
	if err := d.WorldStore(g.ID, 1).IngestWorld(ctx, "", w1); err != nil {
		t.Fatalf("IngestWorld(1): %v", err)
	}

	// LatestSystemScan at turn 1 picks seq 1 over seq 0.
	sc, ok, err := d.LatestSystemScan(ctx, g.ID, 1, 5, 5, 5, 1)
	if err != nil || !ok {
		t.Fatalf("LatestSystemScan(1): ok=%v err=%v", ok, err)
	}
	if sc.Turn != 1 || sc.Seq != 1 || !sc.WormHere || sc.Planets[0].MiningDifficulty != 195 || sc.Planets[0].Gas[0] != model.O2 {
		t.Errorf("LatestSystemScan(1) = %+v", sc)
	}
	// As of turn 0, (5,5,5) was not scanned yet.
	if _, ok, err := d.LatestSystemScan(ctx, g.ID, 1, 5, 5, 5, 0); err != nil || ok {
		t.Errorf("LatestSystemScan(0) for (5,5,5): ok=%v err=%v", ok, err)
	}

	// LatestSystemScans at turn 1 returns both (1,1,1) from turn 0 and (5,5,5) from turn 1 seq 1.
	all, err := d.LatestSystemScans(ctx, g.ID, 1, 1)
	if err != nil {
		t.Fatalf("LatestSystemScans(1): %v", err)
	}
	if len(all) != 2 || all[0].X != 1 || all[0].Turn != 0 || all[1].X != 5 || all[1].Turn != 1 || all[1].Seq != 1 {
		t.Errorf("LatestSystemScans(1) = %+v", all)
	}

	// Wormhole dest is visible at turn 1, not turn 0, and not to species 2.
	wh0, err := d.LatestWormholeDests(ctx, g.ID, 1, 0)
	if err != nil || len(wh0) != 0 {
		t.Errorf("LatestWormholeDests(sp1, 0) = %+v, err=%v", wh0, err)
	}
	wh1, err := d.LatestWormholeDests(ctx, g.ID, 1, 1)
	if err != nil || len(wh1) != 1 || wh1[0].DestX != 1 {
		t.Errorf("LatestWormholeDests(sp1, 1) = %+v, err=%v", wh1, err)
	}
	whSp2, err := d.LatestWormholeDests(ctx, g.ID, 2, 1)
	if err != nil || len(whSp2) != 0 {
		t.Errorf("LatestWormholeDests(sp2, 1) = %+v, err=%v", whSp2, err)
	}
}

func TestKnowledgeDiscardAndRelease(t *testing.T) {
	ctx := t.Context()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	g, err := d.CreateGame(ctx, "life", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSetup(ctx, g.ID, knowledgeTestWorld()); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
		t.Fatal(err)
	}

	// Write candidate observations on open turn 1.
	w1, err := d.WorldStore(g.ID, 1).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	w1.SystemScans = []model.SystemScan{
		{SpeciesID: 1, X: 5, Y: 5, Z: 5, NumPlanets: 1, WormHere: true,
			Planets: []model.PlanetScan{{Orbit: 1, MiningDifficulty: 180}}},
	}
	w1.WormholeDests = []model.WormholeDest{
		{SpeciesID: 1, X: 5, Y: 5, Z: 5, DestX: 1, DestY: 1, DestZ: 1},
	}
	if err := d.WorldStore(g.ID, 1).IngestWorld(ctx, "", w1); err != nil {
		t.Fatal(err)
	}

	// DiscardTurn removes turn 1 candidate observations while keeping turn 0.
	if err := d.DiscardTurn(ctx, g.ID, 1); err != nil {
		t.Fatalf("DiscardTurn(1): %v", err)
	}
	if _, ok, err := d.LatestSystemScan(ctx, g.ID, 1, 5, 5, 5, 1); err != nil || ok {
		t.Errorf("discarded scan leaked: ok=%v err=%v", ok, err)
	}
	if wh, err := d.LatestWormholeDests(ctx, g.ID, 1, 1); err != nil || len(wh) != 0 {
		t.Errorf("discarded wormhole leaked: %+v err=%v", wh, err)
	}
	if sc0, ok, err := d.LatestSystemScan(ctx, g.ID, 1, 1, 1, 1, 1); err != nil || !ok || sc0.Turn != 0 {
		t.Errorf("turn 0 scan damaged by DiscardTurn(1): ok=%v sc=%+v err=%v", ok, sc0, err)
	}

	// Rerun turn 1 with updated observation and release it.
	w1.SystemScans = []model.SystemScan{
		{SpeciesID: 1, X: 5, Y: 5, Z: 5, NumPlanets: 1, WormHere: true,
			Planets: []model.PlanetScan{{Orbit: 1, MiningDifficulty: 222}}},
	}
	w1.WormholeDests = nil
	if err := d.WorldStore(g.ID, 1).IngestWorld(ctx, "", w1); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	sc, ok, err := d.LatestSystemScan(ctx, g.ID, 1, 5, 5, 5, 1)
	if err != nil || !ok || sc.Planets[0].MiningDifficulty != 222 {
		t.Errorf("released rerun scan = %+v ok=%v err=%v", sc, ok, err)
	}
}
