package engine

import (
	"slices"
	"testing"

	"github.com/mdhender/emdar/internal/model"
)

// TestEconEfficiency checks the efficiency curve at and around its knee.
func TestEconEfficiency(t *testing.T) {
	for _, tc := range []struct{ base, want int }{
		{0, 100}, {1999, 100}, {2000, 100}, {2020, 99}, {4000, 52}, {10000, 24},
	} {
		if got := econEfficiency(tc.base); got != tc.want {
			t.Errorf("econEfficiency(%d) = %d, want %d", tc.base, got, tc.want)
		}
	}
}

// TestBuildLocations checks the index rules: species order, one entry per
// system per species, unpopulated colonies and pn 99 skipped, and ships that
// were forced to jump or jumped in combat left out.
func TestBuildLocations(t *testing.T) {
	w := &model.World{
		Galaxy: model.Galaxy{NumSpecies: 2},
		Species: []*model.Species{
			{ID: 2, Ships: []*model.Ship{{X: 5, Y: 5, Z: 5, PN: 1, Status: model.InOrbit}}},
			{ID: 1,
				Namplas: []*model.Nampla{
					{X: 1, Y: 1, Z: 1, PN: 1, Status: model.HomePlanet | model.Populated},
					{X: 1, Y: 1, Z: 1, PN: 2, Status: model.Colony | model.Populated},
					{X: 2, Y: 2, Z: 2, PN: 1, Status: model.Colony},
					{X: 3, Y: 3, Z: 3, PN: 99, Status: model.Populated},
				},
				Ships: []*model.Ship{
					{X: 4, Y: 4, Z: 4, PN: 0, Status: model.InDeepSpace},
					{X: 5, Y: 5, Z: 5, PN: 0, Status: model.ForcedJump},
					{X: 6, Y: 6, Z: 6, PN: 0, Status: model.JumpedInCombat},
					{X: 7, Y: 7, Z: 7, PN: 99, Status: model.InDeepSpace},
					{X: 1, Y: 1, Z: 1, PN: 1, Status: model.InOrbit},
				}},
		},
	}
	want := []model.Location{
		{S: 1, X: 1, Y: 1, Z: 1}, {S: 1, X: 4, Y: 4, Z: 4}, {S: 2, X: 5, Y: 5, Z: 5},
	}
	if got := buildLocations(w); !slices.Equal(got, want) {
		t.Errorf("buildLocations = %v, want %v", got, want)
	}
}
