package engine

import "github.com/mdhender/emdar/internal/model"

// recordSectorSightings records, for every species, the alien colonies and
// ships it sees at the end of the turn in the sectors it occupies: what the
// report's "Aliens at" section shows (#21). It walks the locations index as
// fhc's report did, so the events keep the report's order; the report is
// rendered from them.
func recordSectorSightings(w *model.World, turn int) {
	for _, sp := range speciesInOrder(w) {
		for _, myLoc := range w.Locations {
			if myLoc.S != sp.ID {
				continue
			}
			for _, itsLoc := range w.Locations {
				if itsLoc.S == sp.ID || myLoc.X != itsLoc.X || myLoc.Y != itsLoc.Y || myLoc.Z != itsLoc.Z {
					continue
				}
				alien := w.SpeciesByNumber(itsLoc.S)
				if alien == nil {
					continue
				}
				recordColoniesSeen(w, sp, alien, myLoc, turn)
				recordShipsSeen(w, sp, alien, myLoc, turn)
			}
		}
	}
}

// recordColoniesSeen records the populated colonies of alien that sp sees in
// the sector of myLoc. A hiding colony shows only to a species with a
// populated colony on the same planet, which also sees its PDs and shipyards.
func recordColoniesSeen(w *model.World, sp, alien *model.Species, myLoc model.Location, turn int) {
	for _, np := range alien.Namplas {
		if myLoc.X != np.X || myLoc.Y != np.Y || myLoc.Z != np.Z || np.Status&model.Populated == 0 {
			continue
		}
		shared := false
		for _, own := range sp.Namplas {
			if own.X == np.X && own.Y == np.Y && own.Z == np.Z && own.PN == np.PN && own.Status&model.Populated != 0 {
				shared = true
				break
			}
		}
		if np.Hidden != 0 && !shared {
			continue
		}
		industry := np.MiBase + np.MaBase
		kind := "planet"
		switch {
		case np.Status&model.MiningColony != 0:
			kind = "mining"
		case np.Status&model.ResortColony != 0:
			kind = "resort"
		case np.Status&model.HomePlanet != 0:
			kind = "home"
		case industry > 0:
			kind = "colony"
		}
		c := model.AlienColonySeen{
			SpeciesID: sp.ID, Turn: turn, Source: model.ObservedInSector,
			X: np.X, Y: np.Y, Z: np.Z, PN: np.PN,
			AlienID: alien.ID, AlienName: alien.Name, Name: np.Name, Kind: kind,
			EconBase: approxEconBase(industry), HasEconBase: industry != 0,
			Shared: shared, Hidden: np.Hidden != 0,
		}
		if shared {
			c.PDs, c.Shipyards = np.ItemQuantity[model.PD], np.Shipyards
		}
		w.RecordColonySeen(c)
	}
}

// recordShipsSeen records the ships of alien that sp sees in the sector of
// myLoc. A ship on a surface or under construction shows only to a species
// with a populated colony on the same planet.
func recordShipsSeen(w *model.World, sp, alien *model.Species, myLoc model.Location, turn int) {
	for _, sh := range alien.Ships {
		if sh.PN == 99 || myLoc.X != sh.X || myLoc.Y != sh.Y || myLoc.Z != sh.Z {
			continue
		}
		canHide := true
		for _, own := range sp.Namplas {
			if own.X == sh.X && own.Y == sh.Y && own.Z == sh.Z && own.PN == sh.PN && own.Status&model.Populated != 0 {
				canHide = false
				break
			}
		}
		if canHide && (sh.Status == model.OnSurface || sh.Status == model.UnderConstruction) {
			continue
		}
		distorted := sh.ItemQuantity[model.FD] == sh.Tonnage && sh.Status != model.OnSurface
		ev := shipSeen(sp, alien, sh, turn, model.ObservedInSector, shipName(sh, false, false))
		ev.X, ev.Y, ev.Z = myLoc.X, myLoc.Y, myLoc.Z
		if distorted {
			ev.Distorted, ev.DistortedNo = true, distortedNumber(w, alien.ID)
			ev.AlienName, ev.Name, ev.AgeKnown = "", "", false
		}
		w.RecordShipSeen(ev)
	}
}

// shipSeen is the observation of sh by sp with the given designation, before
// any field distortion is applied.
func shipSeen(sp, alien *model.Species, sh *model.Ship, turn int, src model.ObservationSource, designation string) model.AlienShipSeen {
	return model.AlienShipSeen{
		SpeciesID: sp.ID, Turn: turn, Source: src,
		X: sh.X, Y: sh.Y, Z: sh.Z,
		AlienID: alien.ID, AlienName: alien.Name, Name: sh.Name, Designation: designation,
		Class: sh.Class, Tonnage: sh.Tonnage, ShipType: sh.ShipType, Status: sh.Status, PN: sh.PN,
		Age: max(sh.Age, 0), AgeKnown: sh.Status != model.UnderConstruction,
	}
}

// approxEconBase rounds an economic base as reports and telescopes show it.
func approxEconBase(industry int) int {
	if industry < 100 {
		return (industry + 5) / 10
	}
	return ((industry + 50) / 100) * 10
}

// sectorColonyLabels are the report's words for each kind of colony.
var sectorColonyLabels = map[string]string{
	"mining": "Mining colony", "resort": "Resort colony", "home": "Home planet",
	"colony": "Colony planet", "planet": "Uncolonized planet",
}

// telescopeColonyLabels are the TELESCOPE order's words for each kind.
var telescopeColonyLabels = map[string]string{
	"home": "Home planet", "resort": "Resort colony", "mining": "Mining colony", "colony": "Colony",
}

// alienObservation is one alien colony or ship observation, for walking
// both kinds in their shared sequence.
type alienObservation struct {
	colony *model.AlienColonySeen
	ship   *model.AlienShipSeen
}

// sectorSightings returns the sector sightings of speciesNo recorded in w,
// colonies and ships merged in sequence order.
func sectorSightings(w *model.World, speciesNo int) []alienObservation {
	var out []alienObservation
	i, j := 0, 0
	cols, ships := w.AlienColoniesSeen, w.AlienShipsSeen
	for i < len(cols) || j < len(ships) {
		var o alienObservation
		if j == len(ships) || (i < len(cols) && cols[i].Seq < ships[j].Seq) {
			o.colony = &cols[i]
			i++
		} else {
			o.ship = &ships[j]
			j++
		}
		sp, src := 0, model.ObservationSource("")
		if o.colony != nil {
			sp, src = o.colony.SpeciesID, o.colony.Source
		} else {
			sp, src = o.ship.SpeciesID, o.ship.Source
		}
		if sp == speciesNo && src == model.ObservedInSector {
			out = append(out, o)
		}
	}
	return out
}
