package model_test

import (
	"testing"

	"github.com/mdhender/emdar/internal/model"
)

func TestSpeciesView(t *testing.T) {
	home := &model.System{X: 1, Y: 1, Z: 1, Type: 3, HomeSystem: true}
	home.Planets = []*model.Planet{
		{System: home, Orbit: 1, EconEfficiency: 100, MiningDifficulty: 150},
		{System: home, Orbit: 2, EconEfficiency: 80, MiningDifficulty: 300},
	}
	other := &model.System{X: 5, Y: 5, Z: 5, Type: 4}
	other.Planets = []*model.Planet{{System: other, Orbit: 1, EconEfficiency: 90}}
	model.SetSpeciesBit(&home.VisitedBy, 1)
	model.SetSpeciesBit(&home.VisitedBy, 2)

	sp1 := &model.Species{ID: 1, Name: "One", InitTechLevel: [6]int{1}, TechEps: [6]int{7}, TechLevel: [6]int{10}, Log: []byte("log")}
	sp1.Namplas = []*model.Nampla{
		{Name: "Home", X: 1, Y: 1, Z: 1, PN: 1, Status: model.HomePlanet | model.Populated, Special: 9, Message: 3, Planet: home.Planets[0]},
		{Name: "Named", X: 1, Y: 1, Z: 1, PN: 2, Planet: home.Planets[1]},
	}
	sp1.Ships = []*model.Ship{
		{Name: "Here", X: 1, Y: 1, Z: 1, PN: 1, Status: model.InOrbit, Special: 4},
		{Name: "Lost", X: 9, Y: 9, Z: 9, PN: 1, Status: model.JumpedInCombat},
		{Name: "Pushed", X: 8, Y: 8, Z: 8, Status: model.ForcedJump},
	}
	sp1.NumNamplas, sp1.NumShips = 2, 3
	sp2 := &model.Species{ID: 2, Name: "Two"}
	w := &model.World{Galaxy: model.Galaxy{TurnNumber: 4, NumSpecies: 2, Radius: 20},
		Species: []*model.Species{sp1, sp2}, Systems: []*model.System{home, other},
		Messages: map[int]string{1: "secret"}}

	v := w.SpeciesView(1)
	if v.Galaxy.TurnNumber != 4 || v.Galaxy.Radius != 20 || v.Galaxy.NumSpecies != 0 {
		t.Errorf("galaxy = %+v", v.Galaxy)
	}
	if len(v.Species) != 1 || v.Species[0].Name != "One" {
		t.Fatalf("species = %+v, want only One", v.Species)
	}
	if len(v.Messages) != 0 {
		t.Errorf("messages = %v, want none", v.Messages)
	}
	sp := v.Species[0]
	if sp.InitTechLevel != [6]int{} || sp.TechEps != [6]int{} || sp.TechLevel[0] != 10 || string(sp.Log) != "log" {
		t.Errorf("species fields = %+v", sp)
	}
	if sp.Namplas[0].Special != 0 || sp.Namplas[0].Message != 0 || sp.Ships[0].Special != 0 {
		t.Error("view keeps engine scratch fields")
	}

	// Systems are public: no home flag, other planets or other visitors.
	vh, vo := v.Systems[0], v.Systems[1]
	if vh.HomeSystem || vh.Type != 3 || len(vo.Planets) != 0 {
		t.Errorf("systems = %+v %+v", vh, vo)
	}
	if !model.ContactBit(vh.VisitedBy, 0) || model.ContactBit(vh.VisitedBy, 1) {
		t.Errorf("visited bits = %v, want only species 1", vh.VisitedBy)
	}
	// The home planet's current data shows; an unpopulated named planet's does not.
	if len(vh.Planets) != 1 || vh.Planets[0].EconEfficiency != 100 || sp.Namplas[0].Planet != vh.Planets[0] {
		t.Errorf("home system planets = %+v", vh.Planets)
	}
	if sp.Namplas[1].Planet != nil {
		t.Errorf("unpopulated colony planet = %+v, want none", sp.Namplas[1].Planet)
	}
	if sp.HomePlanet() == nil || sp.HomePlanet() == home.Planets[0] {
		t.Error("home planet is missing or shared with the world")
	}

	// Lost ships have no known location (#9).
	for _, sh := range sp.Ships[1:] {
		if sh.X != -1 || sh.Y != -1 || sh.Z != -1 || sh.PN != -1 {
			t.Errorf("ship %s at %d %d %d %d, want unknown", sh.Name, sh.X, sh.Y, sh.Z, sh.PN)
		}
	}
	if sp.Ships[0].X != 1 {
		t.Errorf("ship Here moved: %+v", sp.Ships[0])
	}

	if w.SpeciesView(3) != nil {
		t.Error("view of a species not in the world is not nil")
	}
}
