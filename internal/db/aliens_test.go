package db_test

import (
	"testing"

	"github.com/mdhender/emdar/internal/model"
)

func TestAlienObservationsRoundTrip(t *testing.T) {
	ctx := t.Context()
	d, g := contactGame(t)
	ws := d.WorldStore(g.ID, 1)
	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	colony := model.AlienColonySeen{SpeciesID: 1, Source: model.ObservedInSector, X: 5, Y: 5, Z: 5, PN: 1,
		AlienID: 2, AlienName: "Two", Name: "Home2", Kind: "home", EconBase: 150, HasEconBase: true,
		Shared: true, PDs: 3, Shipyards: 2, Hidden: true}
	ship := model.AlienShipSeen{SpeciesID: 1, Source: model.ObservedInSector, X: 5, Y: 5, Z: 5, AlienID: 2,
		Distorted: true, DistortedNo: 41, Designation: "TR4 ??? (D)", Class: model.TR, Tonnage: 4,
		ShipType: model.SubLight, Status: model.InDeepSpace, Age: 5}
	scoped := model.AlienShipSeen{SpeciesID: 2, Source: model.ObservedByTelescope, X: 1, Y: 1, Z: 1, PN: 1,
		AlienID: 1, AlienName: "One", Name: "Eye", Designation: "BAS Eye (A2,O1,30000 tons)", Class: model.BA,
		Tonnage: 3, ShipType: model.Starbase, Status: model.InOrbit, Age: 2, AgeKnown: true, GTs: 6}
	colony = w.RecordColonySeen(colony)
	ship = w.RecordShipSeen(ship)
	scoped = w.RecordShipSeen(scoped)
	w.RecordTelescopeNotice(model.TelescopeNotice{SpeciesID: 1, ShipName: "CT Gift", X: 1, Y: 1, Z: 1})
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}

	// A later phase of the turn keeps the turn's observations.
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	colony.Turn, ship.Turn, scoped.Turn = 1, 1, 1
	if len(w.AlienColoniesSeen) != 1 || w.AlienColoniesSeen[0] != colony {
		t.Errorf("colonies reloaded = %+v, want %+v", w.AlienColoniesSeen, colony)
	}
	if len(w.AlienShipsSeen) != 2 || w.AlienShipsSeen[0] != ship || w.AlienShipsSeen[1] != scoped {
		t.Errorf("ships reloaded = %+v", w.AlienShipsSeen)
	}
	if len(w.TelescopeNotices) != 1 || w.TelescopeNotices[0].ShipName != "CT Gift" {
		t.Errorf("notices reloaded = %+v", w.TelescopeNotices)
	}
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatalf("saving the reloaded turn again: %v", err)
	}

	// Reads are of one species, one turn and one source.
	cols, ships, err := d.AlienObservations(ctx, g.ID, 1, 1, model.ObservedInSector)
	if err != nil || len(cols) != 1 || len(ships) != 1 || ships[0] != ship {
		t.Errorf("species 1 sector observations = %+v %+v, err %v", cols, ships, err)
	}
	if cols, ships, err := d.AlienObservations(ctx, g.ID, 1, 1, model.ObservedByTelescope); err != nil || len(cols)+len(ships) != 0 {
		t.Errorf("species 1 telescope observations = %+v %+v, err %v", cols, ships, err)
	}
	if _, ships, err := d.AlienObservations(ctx, g.ID, 2, 1, model.ObservedByTelescope); err != nil || len(ships) != 1 || ships[0] != scoped {
		t.Errorf("species 2 telescope ships = %+v, err %v", ships, err)
	}
	if ns, err := d.TelescopeNotices(ctx, g.ID, 1, 1); err != nil || len(ns) != 1 || ns[0].X != 1 {
		t.Errorf("species 1 notices = %+v, err %v", ns, err)
	}

	// Discard removes them; a released turn keeps them, and a new turn
	// starts with none of its own while the old turn's stay readable.
	if err := d.DiscardTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	if cols, ships, _ := d.AlienObservations(ctx, g.ID, 1, 1, model.ObservedInSector); len(cols)+len(ships) != 0 {
		t.Errorf("after discard: %+v %+v", cols, ships)
	}
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	w.RecordColonySeen(colony)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	w2, err := d.WorldStore(g.ID, 2).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(w2.AlienColoniesSeen)+len(w2.AlienShipsSeen)+len(w2.TelescopeNotices) != 0 {
		t.Errorf("turn 2 starts with observations: %+v", w2.AlienColoniesSeen)
	}
	if cols, _, err := d.AlienObservations(ctx, g.ID, 1, 1, model.ObservedInSector); err != nil || len(cols) != 1 {
		t.Errorf("released turn 1 colonies = %+v, err %v", cols, err)
	}
}
