package model

// SpeciesView returns what species n may read of w through its own eyes: the
// allow-list the species-scope script reader serves (#22). It is a new world
// that shares nothing with w and holds only:
//
//   - the galaxy's turn number and radius;
//   - the public star list: each system's coordinates and star, with no
//     home-system flag, wormhole or planets beyond those below;
//   - the species' own row, colonies and ships, with the fields its turn
//     report and its own orders show it, and without InitTechLevel, tech
//     experience points or engine scratch fields (Special, Message,
//     JustJumped, ArrivedViaWormhole);
//   - the current planet of each of its populated colonies and of its home
//     planet, which its report prints (economic efficiency, mining
//     difficulty, and the penalty derived from the atmosphere);
//   - its own event log.
//
// A ship that jumped in combat or was forced to jump has X, Y, Z and PN of
// -1: the species does not know where it went (#9).
//
// Other species, locations, transactions, messages and knowledge events are
// left out; a species reads its knowledge through its knowledge events. It
// returns nil if n is not a species of w.
func (w *World) SpeciesView(n int) *World {
	src := w.SpeciesByNumber(n)
	if src == nil {
		return nil
	}
	v := &World{Galaxy: Galaxy{TurnNumber: w.Galaxy.TurnNumber, Radius: w.Galaxy.Radius}}
	systems := make(map[[3]int]*System, len(w.Systems))
	for _, s := range w.Systems {
		pub := &System{X: s.X, Y: s.Y, Z: s.Z, Type: s.Type, Color: s.Color, Size: s.Size}
		if ContactBit(s.VisitedBy, n-1) {
			SetSpeciesBit(&pub.VisitedBy, n)
		}
		v.Systems = append(v.Systems, pub)
		systems[[3]int{s.X, s.Y, s.Z}] = pub
	}

	sp := &Species{
		ID: src.ID, Name: src.Name, GovtName: src.GovtName, GovtType: src.GovtType,
		X: src.X, Y: src.Y, Z: src.Z, PN: src.PN,
		RequiredGas: src.RequiredGas, RequiredGasMin: src.RequiredGasMin, RequiredGasMax: src.RequiredGasMax,
		NeutralGas: src.NeutralGas, PoisonGas: src.PoisonGas, AutoOrders: src.AutoOrders,
		TechLevel: src.TechLevel, TechKnowledge: src.TechKnowledge,
		HpOriginalBase: src.HpOriginalBase, EconUnits: src.EconUnits,
		FleetCost: src.FleetCost, FleetPercentCost: src.FleetPercentCost,
		Contact: src.Contact, Ally: src.Ally, Enemy: src.Enemy,
		NumNamplas: src.NumNamplas, NumShips: src.NumShips,
		Log: append([]byte(nil), src.Log...),
	}
	for i, np := range src.Namplas {
		c := &Nampla{
			Name: np.Name, X: np.X, Y: np.Y, Z: np.Z, PN: np.PN, Status: np.Status,
			Hiding: np.Hiding, Hidden: np.Hidden, SiegeEff: np.SiegeEff, Shipyards: np.Shipyards,
			IUsNeeded: np.IUsNeeded, AUsNeeded: np.AUsNeeded, AutoIUs: np.AutoIUs, AutoAUs: np.AutoAUs,
			IUsToInstall: np.IUsToInstall, AUsToInstall: np.AUsToInstall,
			MiBase: np.MiBase, MaBase: np.MaBase, PopUnits: np.PopUnits,
			ItemQuantity: np.ItemQuantity, UseOnAmbush: np.UseOnAmbush,
		}
		if np.Planet != nil && np.PN != 99 && (i == 0 || np.Status&Populated != 0) {
			c.Planet = ownPlanet(systems, np)
		}
		sp.Namplas = append(sp.Namplas, c)
	}
	for _, sh := range src.Ships {
		c := &Ship{
			Name: sh.Name, X: sh.X, Y: sh.Y, Z: sh.Z, PN: sh.PN, Status: sh.Status, ShipType: sh.ShipType,
			DestX: sh.DestX, DestY: sh.DestY, DestZ: sh.DestZ,
			Class: sh.Class, Tonnage: sh.Tonnage, ItemQuantity: sh.ItemQuantity, Age: sh.Age,
			RemainingCost: sh.RemainingCost, LoadingPoint: sh.LoadingPoint, UnloadingPoint: sh.UnloadingPoint,
		}
		if sh.Status == JumpedInCombat || sh.Status == ForcedJump {
			c.X, c.Y, c.Z, c.PN = -1, -1, -1, -1
		}
		sp.Ships = append(sp.Ships, c)
	}
	v.Species = []*Species{sp}
	return v
}

// ownPlanet copies the planet under one of the species' own colonies into
// the view's system there, once.
func ownPlanet(systems map[[3]int]*System, np *Nampla) *Planet {
	s := systems[[3]int{np.X, np.Y, np.Z}]
	if s == nil {
		return nil
	}
	for _, p := range s.Planets {
		if p.Orbit == np.Planet.Orbit {
			return p
		}
	}
	pl := np.Planet
	p := &Planet{
		System: s, Orbit: pl.Orbit, TemperatureClass: pl.TemperatureClass, PressureClass: pl.PressureClass,
		Gas: pl.Gas, GasPercent: pl.GasPercent, Diameter: pl.Diameter, Gravity: pl.Gravity,
		MiningDifficulty: pl.MiningDifficulty, EconEfficiency: pl.EconEfficiency,
	}
	s.Planets = append(s.Planets, p)
	return p
}
