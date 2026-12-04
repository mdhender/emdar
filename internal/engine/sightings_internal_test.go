package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/model"
)

// TestRecordSectorSightings checks what a species sees of an alien in a
// shared sector (#21): hiding colonies and landed or unfinished ships only
// from a populated colony on the same planet, which also shows PDs and
// shipyards; and a field-distorted ship as a number, with no name or age.
func TestRecordSectorSightings(t *testing.T) {
	far := &model.System{X: 5, Y: 5, Z: 5}
	home := &model.System{X: 1, Y: 1, Z: 1}
	sp1 := &model.Species{ID: 1, Name: "One", Namplas: []*model.Nampla{
		{Name: "Home", X: 1, Y: 1, Z: 1, PN: 1, Status: model.HomePlanet | model.Populated},
		{Name: "Pit", X: 5, Y: 5, Z: 5, PN: 2, Status: model.Colony | model.Populated},
	}}
	sp2 := &model.Species{ID: 2, Name: "Two"}
	sp2.InitTechLevel[model.LS] = 7
	outpost := &model.Nampla{Name: "Outpost", X: 5, Y: 5, Z: 5, PN: 1, Status: model.Colony | model.Populated, MiBase: 60, MaBase: 5, Shipyards: 2}
	outpost.ItemQuantity[model.PD] = 5
	sneaky := &model.Nampla{Name: "Sneaky", X: 5, Y: 5, Z: 5, PN: 1, Status: model.Colony | model.Populated, MiBase: 100, Hidden: 1}
	bunker := &model.Nampla{Name: "Bunker", X: 5, Y: 5, Z: 5, PN: 2, Status: model.Colony | model.Populated, MiBase: 120, MaBase: 30, Shipyards: 1, Hidden: 1}
	bunker.ItemQuantity[model.PD] = 4
	empty := &model.Nampla{Name: "Empty", X: 5, Y: 5, Z: 5, PN: 3, Status: model.MiningColony | model.Populated}
	spyBase := &model.Nampla{Name: "SpyBase", X: 1, Y: 1, Z: 1, PN: 2, Status: model.Colony | model.Populated, MiBase: 40, Hidden: 1}
	sp2.Namplas = []*model.Nampla{outpost, sneaky, bunker, empty, spyBase}

	scout := &model.Ship{Name: "Scout", X: 5, Y: 5, Z: 5, PN: 1, Status: model.InOrbit, Class: model.CS, Tonnage: 6, Age: 3}
	lander := &model.Ship{Name: "Lander", X: 5, Y: 5, Z: 5, PN: 1, Status: model.OnSurface, Class: model.TR, Tonnage: 1}
	hull := &model.Ship{Name: "Hull", X: 5, Y: 5, Z: 5, PN: 1, Status: model.UnderConstruction, Class: model.CS, Tonnage: 6}
	sharedLander := &model.Ship{Name: "SharedLander", X: 5, Y: 5, Z: 5, PN: 2, Status: model.OnSurface, Class: model.TR, Tonnage: 2, Age: 1}
	sharedLander.ItemQuantity[model.FD] = 2 // a landed ship is never distorted
	sharedHull := &model.Ship{Name: "SharedHull", X: 5, Y: 5, Z: 5, PN: 2, Status: model.UnderConstruction, Class: model.CS, Tonnage: 6}
	ghost := &model.Ship{Name: "Ghost", X: 5, Y: 5, Z: 5, Status: model.InDeepSpace, Class: model.TR, ShipType: model.SubLight, Tonnage: 4, Age: 5}
	ghost.ItemQuantity[model.FD] = 4
	gone := &model.Ship{Name: "Gone", X: 5, Y: 5, Z: 5, PN: 99}
	sp2.Ships = []*model.Ship{scout, lander, hull, sharedLander, sharedHull, ghost, gone}

	w := &model.World{Galaxy: model.Galaxy{NumSpecies: 2}, Systems: []*model.System{home, far}, Species: []*model.Species{sp1, sp2}}
	w.Locations = buildLocations(w)
	recordSectorSightings(w, 4)

	var got []string
	for _, c := range w.AlienColoniesSeen {
		if c.SpeciesID != 1 {
			continue
		}
		got = append(got, fmt.Sprintf("%d %d,%d,%d %s %s#%d %s %d/%v %v %d %d %v",
			c.Seq, c.X, c.Y, c.Z, c.AlienName, c.Name, c.PN, c.Kind, c.EconBase, c.HasEconBase, c.Shared, c.PDs, c.Shipyards, c.Hidden))
	}
	for _, sh := range w.AlienShipsSeen {
		if sh.SpeciesID != 1 {
			continue
		}
		got = append(got, fmt.Sprintf("%d %q %q %v/%d %q age %d/%v", sh.Seq, sh.AlienName, sh.Name, sh.Distorted, sh.DistortedNo, sh.Designation, sh.Age, sh.AgeKnown))
	}
	want := []string{
		"0 5,5,5 Two Outpost#1 colony 7/true false 0 0 false",
		"1 5,5,5 Two Bunker#2 colony 20/true true 4 1 true",
		"2 5,5,5 Two Empty#3 mining 0/false false 0 0 false",
		`3 "Two" "Scout" false/0 "CS Scout (A3,O1)" age 3/true`,
		`4 "Two" "SharedLander" false/0 "TR2 SharedLander (A1,L2)" age 1/true`,
		`5 "Two" "SharedHull" false/0 "CS SharedHull (C)" age 0/false`,
		fmt.Sprintf(`6 "" "" true/%d "TR4 ??? (D)" age 5/false`, distortedNumber(w, 2)),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("species 1 sightings:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, sh := range w.AlienShipsSeen {
		if sh.Turn != 4 || sh.Source != model.ObservedInSector {
			t.Errorf("ship %+v: turn %d source %q", sh, sh.Turn, sh.Source)
		}
	}

	// Species 2 sees Pit from Bunker on the same planet, and One's home planet.
	var seen2 []string
	for _, c := range w.AlienColoniesSeen {
		if c.SpeciesID == 2 {
			seen2 = append(seen2, fmt.Sprintf("%s#%d %s shared=%v", c.Name, c.PN, c.Kind, c.Shared))
		}
	}
	if want := "Pit#2 planet shared=true Home#1 home shared=false"; strings.Join(seen2, " ") != want {
		t.Errorf("species 2 sightings: %v, want %s", seen2, want)
	}
}
