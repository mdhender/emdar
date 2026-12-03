package engine

import (
	"bytes"
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
)

// CreateOrders writes default orders for the species of the game that want
// says need them, in species order, and appends message (the gamemaster's
// note to a species that sent no orders, fhc's noorders.txt) to each one's
// log. It returns the orders, keyed by species number.
// fhc: createOrders.
func (e *Engine) CreateOrders(ctx context.Context, message []byte, want func(speciesNumber int) bool) (Orders, error) {
	// The orders are worked out on a copy of the world: writing them
	// changes ships and planets in memory, which fhc never saves.
	scratch, err := e.LoadWorld(ctx)
	if err != nil {
		return nil, err
	}
	w, err := e.LoadWorld(ctx)
	if err != nil {
		return nil, err
	}
	orders := Orders{}
	note := messageText(message)
	for _, sp := range speciesInOrder(scratch) {
		if !want(sp.ID) {
			continue
		}
		orders[sp.ID] = DefaultOrders(scratch, sp)
		saved := w.SpeciesByNumber(sp.ID)
		saved.Log = append(saved.Log, note...)
	}
	if err := e.IngestWorld(ctx, w); err != nil {
		return nil, err
	}
	return orders, nil
}

// messageText returns message as fhc copies a text file into a log: line
// by line, each line ended at its first CR or LF with a single LF and cut to
// 130 bytes.
func messageText(message []byte) []byte {
	var out []byte
	for len(message) > 0 {
		line := message
		if i := bytes.IndexByte(message, '\n'); i >= 0 {
			line, message = message[:i+1], message[i+1:]
		} else {
			message = nil
		}
		if i := bytes.IndexAny(line, "\r\n"); i >= 0 {
			line = append(line[:i:i], '\n')
		}
		out = append(out, line[:min(len(line), 130)]...)
	}
	return out
}

// DefaultOrders returns the orders fh gives a species that sent none: it
// installs units on colonies, unloads and develops for transports, jumps
// each one-ton transport to the nearest star the species has not visited
// and scans there, and keeps production and construction going. It changes
// sp and w in memory as it goes, so give it a world that will not be saved.
// fhc: NoOrdersForSpecies.
func DefaultOrders(w *model.World, sp *model.Species) []byte {
	var b bytes.Buffer
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	name := func(sh *model.Ship) string { return shipName(sh, true, false) }
	mishap := func(sh *model.Ship, x, y, z int) {
		if x == -1 {
			pr("Mishap chance = ???")
			return
		}
		chance := 10000
		if gv := sp.TechLevel[model.GV]; gv > 0 {
			chance = 100 * ((x-sh.X)*(x-sh.X) + (y-sh.Y)*(y-sh.Y) + (z-sh.Z)*(z-sh.Z)) / gv
		}
		if sh.Age > 0 && chance < 10000 {
			success := 10000 - chance
			success -= (2 * sh.Age * success) / 100
			chance = 10000 - success
		}
		chance = min(chance, 10000)
		pr("mishap chance = %d.%02d%%", chance/100, chance%100)
	}
	// namplaAt returns the nampla a loading or unloading point names: an
	// index, or 9999 for the home planet.
	namplaAt := func(point int) *model.Nampla {
		if point == 9999 {
			point = 0
		}
		return sp.Namplas[point]
	}
	sameSector := func(sh *model.Ship, np *model.Nampla) bool {
		return sh.X == np.X && sh.Y == np.Y && sh.Z == np.Z
	}
	atNampla := func(sh *model.Ship, np *model.Nampla) bool {
		return sameSector(sh, np) && sh.PN == np.PN
	}
	ships := sp.Ships[:sp.NumShips]
	namplas := sp.Namplas[:sp.NumNamplas]

	for _, sh := range ships {
		sh.Special = 0
	}

	pr("START PRE-DEPARTURE\n")
	pr("; Place pre-departure orders here.\n\n")
	for ni, np := range namplas {
		if np.PN == 99 {
			continue
		}
		// Install the units of colonies loaded by DEVELOP.
		if np.AutoIUs != 0 {
			pr("\tInstall\t%d IU\tPL %s\n", np.AutoIUs, np.Name)
		}
		if np.AutoAUs != 0 {
			pr("\tInstall\t%d AU\tPL %s\n", np.AutoAUs, np.Name)
		}
		if np.AutoIUs != 0 || np.AutoAUs != 0 {
			pr("\n")
		}
		np.ItemQuantity[model.CU] -= np.AutoIUs + np.AutoAUs

		// Unload transports with colonists here: at their unloading point
		// if DEVELOP loaded them, or at a small populated colony outside
		// the home sector.
		for _, sh := range ships {
			if sh.PN == 99 || !atNampla(sh, np) || sh.Status == model.JumpedInCombat || sh.Status == model.ForcedJump ||
				sh.Class != model.TR || sh.ItemQuantity[model.CU] < 1 {
				continue
			}
			atUnloadingPoint := sh.LoadingPoint != 0 && (sh.UnloadingPoint == ni || (sh.UnloadingPoint == 9999 && ni == 0))
			homeSector := np.X == namplas[0].X && np.Y == namplas[0].Y && np.Z == namplas[0].Z
			if !atUnloadingPoint && (np.Status&model.Populated == 0 || np.MiBase+np.MaBase >= 2000 || homeSector) {
				continue
			}
			if n := sh.LoadingPoint; n == ni || (n == 9999 && ni == 0) {
				continue // just loaded here
			}
			pr("\tUnload\tTR%d%s %s\n\n", sh.Tonnage, model.ShipType[sh.ShipType], sh.Name)
			np.ItemQuantity[model.CU] = 0
			sh.Special = sh.LoadingPoint
			sh.UnloadingPoint = ni
			if ni == 0 {
				sh.UnloadingPoint = 9999
			}
		}

		if np.Status&model.HomePlanet != 0 || np.ItemQuantity[model.CU] == 0 ||
			(np.ItemQuantity[model.IU] == 0 && np.ItemQuantity[model.AU] == 0) {
			continue
		}
		if np.ItemQuantity[model.IU] > 0 {
			pr("\tInstall\t0 IU\tPL %s\n", np.Name)
		}
		if np.ItemQuantity[model.AU] > 0 {
			pr("\tInstall\t0 AU\tPL %s\n\n", np.Name)
		}
	}
	pr("END\n\n")

	pr("START JUMPS\n")
	pr("; Place jump orders here.\n\n")
	for _, sh := range ships {
		sh.JustJumped = 0
	}
	// Transports DEVELOP loaded go to the planet that sent them, and
	// transports AUTO unloaded go back to their unloading point.
	for _, sh := range ships {
		if sh.Status == model.JumpedInCombat || sh.Status == model.ForcedJump || sh.PN == 99 || sh.JustJumped != 0 {
			continue
		}
		if sh.Special != 0 {
			dest := namplaAt(sh.Special)
			pr("\tJump\t%s, PL %s\t; ", name(sh), dest.Name)
			mishap(sh, dest.X, dest.Y, dest.Z)
			pr("\n\n")
			sh.JustJumped = 1
			continue
		}
		if sh.UnloadingPoint != 0 {
			dest := namplaAt(sh.UnloadingPoint)
			if dest.X == sh.X && dest.Y == sh.Y && dest.Z == sh.Z {
				continue
			}
			pr("\tJump\t%s, PL %s\t; ", name(sh), dest.Name)
			mishap(sh, dest.X, dest.Y, dest.Z)
			pr("\n\n")
			sh.JustJumped = 1
		}
	}
	// One-ton transports explore.
	for _, sh := range ships {
		if sh.PN == 99 || sh.Status == model.UnderConstruction || sh.Status == model.JumpedInCombat ||
			sh.Status == model.ForcedJump || sh.JustJumped != 0 {
			continue
		}
		if sh.Class != model.TR || sh.Tonnage != 1 || sh.ShipType != model.FTL {
			continue
		}
		pr("\tJump\tTR1 %s, ", sh.Name)
		star := closestUnvisitedStar(w, sp, sh)
		x, y, z := -1, sh.DestY, sh.DestZ
		if star != nil {
			x, y, z = star.X, star.Y, star.Z
			pr("%d %d %d", x, y, z)
		} else {
			pr("???")
		}
		pr("\n\t\t\t; Age %d, now at %d %d %d, ", sh.Age, sh.X, sh.Y, sh.Z)
		mishap(sh, x, y, z)
		sh.DestX, sh.DestY, sh.DestZ = x, y, z
		pr("\n\n")
		sh.JustJumped = 1
	}
	pr("END\n\n")

	pr("START PRODUCTION\n")
	for ni := len(namplas) - 1; ni >= 0; ni-- {
		np := namplas[ni]
		if np.PN == 99 || (np.MiBase == 0 && np.Status&model.ResortColony == 0) ||
			(np.MaBase == 0 && np.Status&model.MiningColony == 0) {
			continue
		}
		pr("    PRODUCTION PL %s\n", np.Name)
		switch {
		case np.Status&model.MiningColony != 0:
			pr("    ; The above PRODUCTION order is required for this mining colony, even\n")
			pr("    ;  if no other production orders are given for it.\n")
		case np.Status&model.ResortColony != 0:
			pr("    ; The above PRODUCTION order is required for this resort colony, even\n")
			pr("    ;  though no other production orders can be given for it.\n")
		default:
			pr("    ; Place production orders here for planet %s.\n\n", np.Name)
		}

		// Build units for the colonists ships are bringing.
		if np.IUsNeeded != 0 {
			pr("\tBuild\t%d IU\n", np.IUsNeeded)
		}
		if np.AUsNeeded != 0 {
			pr("\tBuild\t%d AU\n", np.AUsNeeded)
		}
		if np.IUsNeeded != 0 || np.AUsNeeded != 0 {
			pr("\n")
		}
		if np.Status&(model.MiningColony|model.ResortColony) != 0 {
			continue
		}

		if n := np.Special / 5; n > 0 {
			pr("\tRecycle\t%d RM\n\n", 5*n)
		}

		// DEVELOP for the transports AUTO sends here.
		for _, sh := range ships {
			if sh.PN == 99 || sh.Special == 0 || np != namplaAt(sh.Special) {
				continue
			}
			pr("\tDevelop\tPL %s, TR%d%s %s\n\n", namplaAt(sh.UnloadingPoint).Name, sh.Tonnage, model.ShipType[sh.ShipType], sh.Name)
		}

		// Keep building unfinished ships, and starbases up to the MA limit.
		for _, sh := range ships {
			if sh.PN == 99 || !atNampla(sh, np) {
				continue
			}
			if sh.Status == model.UnderConstruction {
				pr("\tContinue\t%s, %d\t; Left to pay = %d\n\n", name(sh), sh.RemainingCost, sh.RemainingCost)
				continue
			}
			if sh.ShipType != model.Starbase {
				continue
			}
			if j := (sp.TechLevel[model.MA] / 2) - sh.Tonnage; j >= 1 {
				pr("\tContinue\tBAS %s, %d\t; Current tonnage = %s\n\n", sh.Name, 100*j, commas(10000*sh.Tonnage))
			}
		}

		// DEVELOP a colony whose economic base is under 200.
		n := np.MiBase + np.MaBase + np.IUsNeeded + np.AUsNeeded
		if np.Status&model.Colony != 0 && n < 2000 && np.PopUnits > 0 {
			nn := min(np.PopUnits, 2000-n)
			pr("\tDevelop\t%d\n\n", 2*nn)
			np.IUsNeeded += nn
		}

		// The home planet and big colonies DEVELOP the small colonies in
		// their sector.
		if n >= 2000 || np.Status&model.HomePlanet != 0 {
			for i := 1; i < len(namplas); i++ {
				other := namplas[i]
				if i == ni || other.PN == 99 || other.X != np.X || other.Y != np.Y || other.Z != np.Z {
					continue
				}
				n := other.MiBase + other.MaBase + other.IUsNeeded + other.AUsNeeded
				if n == 0 {
					continue
				}
				n += min(other.ItemQuantity[model.IU]+other.ItemQuantity[model.AU], other.ItemQuantity[model.CU])
				if n >= 2000 {
					continue
				}
				nn := min(2000-n, np.PopUnits)
				pr("\tDevelop\t%d\tPL %s\n\n", 2*nn, other.Name)
				other.AUsNeeded += nn
			}
		}
	}
	pr("END\n\n")

	pr("START POST-ARRIVAL\n")
	pr("; Place post-arrival orders here.\n\n")
	pr("\tAuto\n\n")
	// Scan with the one-ton transports that are not going to a populated
	// colony of the species outside the home planet.
	for _, sh := range ships {
		if sh.PN == 99 || sh.Status == model.UnderConstruction || sh.Class != model.TR || sh.Tonnage != 1 ||
			sh.ShipType != model.FTL || sh.DestX == -1 {
			continue
		}
		found := false
		for _, np := range namplas[1:] {
			if np.PN != 99 && np.X == sh.DestX && np.Y == sh.DestY && np.Z == sh.DestZ && np.Status&model.Populated != 0 {
				found = true
				break
			}
		}
		if !found {
			pr("\tScan\tTR1 %s\n", sh.Name)
		}
	}
	pr("END\n\n")
	return b.Bytes()
}

// closestUnvisitedStar returns the star nearest ship that sp has not
// visited, the first one when several are as near, and marks it visited so
// no other ship goes there; or nil if sp has visited every star.
// fhc: closest_unvisited_star.
func closestUnvisitedStar(w *model.World, sp *model.Species, ship *model.Ship) *model.System {
	var closest *model.System
	best := 999999
	for _, s := range w.Systems {
		if model.ContactBit(s.VisitedBy, sp.ID-1) {
			continue
		}
		d := (ship.X-s.X)*(ship.X-s.X) + (ship.Y-s.Y)*(ship.Y-s.Y) + (ship.Z-s.Z)*(ship.Z-s.Z)
		if d < best {
			best, closest = d, s
		}
	}
	if closest != nil {
		model.SetSpeciesBit(&closest.VisitedBy, sp.ID)
	}
	return closest
}
