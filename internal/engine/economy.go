package engine

import "github.com/mdhender/emdar/internal/model"

// Economy is what a named planet produces in a turn, as the turn report
// works it out at the start of the turn.
type Economy struct {
	LSN     int // life support needed on the planet
	Penalty int // production penalty in percent, from LSN and life support tech

	RawMaterials int // raw material units mined this turn
	Capacity     int // production capacity this turn
	CarriedRM    int // raw material units carried over from last turn
	Available    int // the lesser of raw materials (with those carried) and capacity
	Surplus      int // raw material units left over when capacity is the limit
	Maintenance  int // fleet maintenance taken from Available
	Spendable    int // Available less Maintenance

	// ColonyEUs is what a mining or resort colony generates for the species
	// after maintenance; 0 for other planets.
	ColonyEUs int
}

// PlanetEconomy works out what np, a named planet of sp, produces this turn.
// fhc: do_planet_report (the production figures).
func PlanetEconomy(sp *model.Species, np *model.Nampla) Economy {
	planet := np.Planet
	fleet := min(sp.FleetPercentCost, 10000)
	maintenance := func(n int) int { return (fleet*n + 5000) / 10000 }

	var e Economy
	e.LSN = lifeSupportNeeded(sp, sp.HomePlanet(), planet)
	if e.LSN != 0 {
		e.Penalty = (100 * e.LSN) / sp.TechLevel[model.LS]
	}

	rm := (10 * sp.TechLevel[model.MI] * np.MiBase) / planet.MiningDifficulty
	pc := (sp.TechLevel[model.MA] * np.MaBase) / 10
	rm -= (e.Penalty * rm) / 100
	rm = ((planet.EconEfficiency * rm) + 50) / 100
	pc -= (e.Penalty * pc) / 100
	pc = ((planet.EconEfficiency * pc) + 50) / 100
	e.RawMaterials, e.Capacity = rm, pc

	switch {
	case np.Status&model.MiningColony != 0:
		n := (2 * rm) / 3
		e.ColonyEUs = n - maintenance(n)
	case np.Status&model.ResortColony != 0:
		n := (2 * pc) / 3
		e.ColonyEUs = n - maintenance(n)
	}

	e.CarriedRM = np.ItemQuantity[model.RM]
	rm += e.CarriedRM
	e.Available = min(rm, pc)
	e.Surplus = max(rm-pc, 0)
	e.Maintenance = maintenance(e.Available)
	e.Spendable = e.Available - e.Maintenance
	return e
}
