package engine

import (
	"fmt"
	"strings"

	"github.com/mdhender/emdar/internal/model"
)

// Stats returns the gamemaster's table of statistics for each species and
// the averages over all of them: tech levels, production, planets, ships,
// shipyards, combat power and banked economic units.
// fhc: statsCommand, less its "loading data" lines.
func Stats(w *model.World) string {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	var allTech, minTech, maxTech [6]int
	for i := range minTech {
		minTech[i] = 32000
	}
	nSpecies, nPopPl, nYards, nWarships, nStarbases, nTransports := 0, 0, 0, 0, 0, 0
	allProduction, allWarshipTons, allStarbaseTons, allTransportTons := 0, 0, 0, 0
	minPopPl, maxPopPl := 32000, 0
	minProduction, maxProduction := 1000000000, 0
	minYards, maxYards := 32000, 0
	minWarships, maxWarships := 32000, 0
	minStarbases, maxStarbases := 32000, 0
	minTransports, maxTransports := 32000, 0
	totalEU, minEU, maxEU := 0, 1000000000, 0

	pr("SP Species               Tech Levels        Total  Num Num  Num  Offen.  Defen.  Econ\n")
	pr(" # Name             MI  MA  ML  GV  LS  BI  Prod.  Pls Shps Yrds  Power   Power  Units\n")
	pr("----------------------------------------------------------------------------------------\n")

	for _, sp := range speciesInOrder(w) {
		nSpecies++
		fleetPercentCost := min(sp.FleetPercentCost, 10000)

		pr("%2d", sp.ID)
		pr(" %-15.15s", sp.Name)
		for i, tl := range sp.TechLevel {
			pr("%4d", tl)
			allTech[i] += tl
			minTech[i] = min(minTech[i], tl)
			maxTech[i] = max(maxTech[i], tl)
		}

		// Production, after the life support penalty, economic efficiency
		// and fleet maintenance, and the defensive power of the planets.
		production, defensive, offensive, yards, popPlanets := 0, 0, 0, 0, 0
		home := sp.HomePlanet()
		for _, np := range sp.Namplas[:sp.NumNamplas] {
			if np.PN == 99 {
				continue
			}
			yards += np.Shipyards
			nYards += np.Shipyards
			pl := np.Planet
			rm := (10 * sp.TechLevel[model.MI] * np.MiBase) / pl.MiningDifficulty
			capacity := (sp.TechLevel[model.MA] * np.MaBase) / 10
			penalty := 0
			if ls := lifeSupportNeeded(sp, home, pl); ls != 0 {
				penalty = (100 * ls) / sp.TechLevel[model.LS]
			}
			rm -= (penalty * rm) / 100
			rm = ((pl.EconEfficiency * rm) + 50) / 100
			capacity -= (penalty * capacity) / 100
			capacity = ((pl.EconEfficiency * capacity) + 50) / 100
			var n1 int
			switch {
			case np.Status&model.MiningColony != 0:
				n1 = (2 * rm) / 3
			case np.Status&model.ResortColony != 0:
				n1 = (2 * capacity) / 3
			default:
				n1 = min(rm, capacity)
			}
			production += n1 - ((fleetPercentCost*n1)+5000)/10000

			tons := np.ItemQuantity[model.PD] / 200
			if tons < 1 && np.ItemQuantity[model.PD] > 0 {
				tons = 1
			}
			defensive += power(tons)
			if np.Status&model.Populated != 0 {
				nPopPl++
				popPlanets++
			}
		}
		pr("%7d%4d", production, popPlanets)
		minProduction, maxProduction = min(minProduction, production), max(maxProduction, production)
		minPopPl, maxPopPl = min(minPopPl, popPlanets), max(maxPopPl, popPlanets)
		minYards, maxYards = min(minYards, yards), max(maxYards, yards)
		allProduction += production

		ships, transports, starbases, warships := 0, 0, 0, 0
		for _, sh := range sp.Ships[:sp.NumShips] {
			if sh.PN == 99 || sh.Status == model.UnderConstruction {
				continue
			}
			ships++
			switch {
			case sh.ShipType == model.Starbase:
				defensive += power(sh.Tonnage)
				allStarbaseTons += sh.Tonnage
				nStarbases++
				starbases++
			case sh.Class == model.TR:
				allTransportTons += sh.Tonnage
				nTransports++
				transports++
			default:
				if sh.ShipType == model.SubLight {
					defensive += power(sh.Tonnage)
				} else {
					offensive += power(sh.Tonnage)
				}
				allWarshipTons += sh.Tonnage
				nWarships++
				warships++
			}
		}
		minWarships, maxWarships = min(minWarships, warships), max(maxWarships, warships)
		minStarbases, maxStarbases = min(minStarbases, starbases), max(maxStarbases, starbases)
		minTransports, maxTransports = min(minTransports, transports), max(maxTransports, transports)

		ml := sp.TechLevel[model.ML]
		offensive += (ml * offensive) / 50
		defensive += (ml * defensive) / 50
		if ml == 0 {
			offensive, defensive = 0, 0
		}
		pr("%5d", ships)
		pr("%5d", yards)
		pr("%8d%8d", offensive/10, defensive/10)

		totalEU += sp.EconUnits
		minEU, maxEU = min(minEU, sp.EconUnits), max(maxEU, sp.EconUnits)
		pr("%9d\n", sp.EconUnits)
	}
	if nSpecies == 0 {
		return b.String()
	}

	// Averages are rounded; counts are shown to one decimal.
	m := nSpecies / 2
	pr("\n")
	for i := range allTech {
		pr("Average %s tech level = %d (min = %d, max = %d)\n", model.TechName[i], (allTech[i]+m)/nSpecies, minTech[i], maxTech[i])
	}

	// fleet prints the count and size lines of one kind of ship.
	fleet := func(kind, size string, n, tons, minN, maxN int) {
		i := ((10 * n) + m) / nSpecies
		pr("\nAverage number of %s per species = %d.%d (min = %d, max = %d)\n", kind, i/10, i%10, minN, maxN)
		avg := (10000 * tons) / max(n, 1)
		pr("Average %s size = %s tons\n", size, commas(1000*((avg+500)/1000)))
		avg = (10000 * tons) / nSpecies
		pr("Average total %s tonnage per species = %s tons\n", size, commas(1000*((avg+500)/1000)))
	}
	fleet("warships", "warship", nWarships, allWarshipTons, minWarships, maxWarships)
	fleet("starbases", "starbase", nStarbases, allStarbaseTons, minStarbases, maxStarbases)
	fleet("transports", "transport", nTransports, allTransportTons, minTransports, maxTransports)

	avg := ((10 * nYards) + m) / nSpecies
	pr("\nAverage number of shipyards per species = %d.%d (min = %d, max = %d)\n", avg/10, avg%10, minYards, maxYards)
	avg = ((10 * nPopPl) + m) / nSpecies
	pr("\nAverage number of populated planets per species = %d.%d (min = %d, max = %d)\n", avg/10, avg%10, minPopPl, maxPopPl)
	pr("Average total production per species = %d (min = %d, max = %d)\n", (allProduction+m)/nSpecies, minProduction, maxProduction)
	pr("\nAverage banked economic units per species = %d (min = %d, max = %d)\n", (totalEU+m)/nSpecies, minEU, maxEU)
	return b.String()
}
