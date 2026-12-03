package engine

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
)

// runLocations runs the locations phase. It takes no orders. It recomputes
// every planet's economic efficiency from the colonies on it, then rebuilds
// the locations index: where each species has a populated colony or a ship.
// fhc: locationCommand and do_locations in internal/game/location.go.
func runLocations(_ context.Context, st *PhaseState) error {
	if err := updateEconEfficiency(st.World); err != nil {
		return err
	}
	st.World.Locations = buildLocations(st.World)
	return nil
}

// speciesInOrder returns the species in species-number order, the order fhc
// visits them in.
func speciesInOrder(w *model.World) []*model.Species {
	var out []*model.Species
	for n := 1; n <= w.Galaxy.NumSpecies; n++ {
		if sp := w.SpeciesByNumber(n); sp != nil {
			out = append(out, sp)
		}
	}
	return out
}

// updateEconEfficiency sets each planet's economic efficiency from the total
// mining and manufacturing base of the colonies on it (home planets do not
// count). Up to 2000 the efficiency is 100%; above that, each extra 20 units
// of base adds only one unit of output.
func updateEconEfficiency(w *model.World) error {
	total := map[*model.Planet]int{}
	for _, sp := range speciesInOrder(w) {
		for _, np := range sp.Namplas {
			if np.PN == 99 || np.Status&model.HomePlanet != 0 {
				continue
			}
			if np.Planet == nil {
				return fmt.Errorf("locations: species %d: colony %q at %d %d %d #%d has no planet",
					sp.ID, np.Name, np.X, np.Y, np.Z, np.PN)
			}
			total[np.Planet] += np.MiBase + np.MaBase
		}
	}
	for _, s := range w.Systems {
		for _, p := range s.Planets {
			p.EconEfficiency = econEfficiency(total[p])
		}
	}
	return nil
}

// econEfficiency returns the economic efficiency, in percent, of a planet
// whose colonies have the given total economic base.
func econEfficiency(totalBase int) int {
	diff := totalBase - 2000
	if diff <= 0 {
		return 100
	}
	return (100 * (diff/20 + 2000)) / totalBase
}

// buildLocations returns the locations index: for each species in turn, every
// distinct system holding one of its populated colonies or one of its ships,
// in the order first seen. Ships that were forced to jump or jumped during
// combat are not counted.
func buildLocations(w *model.World) []model.Location {
	var locs []model.Location
	for _, sp := range speciesInOrder(w) {
		seen := map[[3]int]bool{}
		add := func(x, y, z int) {
			if k := [3]int{x, y, z}; !seen[k] {
				seen[k] = true
				locs = append(locs, model.Location{S: sp.ID, X: x, Y: y, Z: z})
			}
		}
		for _, np := range sp.Namplas {
			if np.PN != 99 && np.Status&model.Populated != 0 {
				add(np.X, np.Y, np.Z)
			}
		}
		for _, sh := range sp.Ships {
			if sh.PN == 99 || sh.Status == model.ForcedJump || sh.Status == model.JumpedInCombat {
				continue
			}
			add(sh.X, sh.Y, sh.Z)
		}
	}
	return locs
}
