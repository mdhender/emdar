package engine

import "github.com/mdhender/emdar/internal/model"

// LifeSupportNeeded returns the life support sp needs on colony, given its
// home planet home; 99 when any of them is missing.
// fhc: life_support_needed.
func LifeSupportNeeded(sp *model.Species, home, colony *model.Planet) int {
	return lifeSupportNeeded(sp, home, colony)
}

// CargoRoom returns how many more units of cargo sh can carry.
func CargoRoom(sh *model.Ship) int { return capacity(sh) }

// ShipDesignation returns a ship's name as orders give it, such as
// "TR10 Hauler" or "ES Guard".
func ShipDesignation(sh *model.Ship) string { return shipName(sh, true, true) }

// AlienShipDesignation returns a ship's designation as another species sees it,
// masking its name when field distorters are active.
func AlienShipDesignation(sh *model.Ship) string { return shipName(sh, true, false) }

// DistortedSpeciesNumber returns the species number other species see for a
// field-distorted ship belonging to speciesNumber.
func DistortedSpeciesNumber(w *model.World, speciesNumber int) int {
	return distortedNumber(w, speciesNumber)
}

// StellarType returns a star's type, color and size code, such as "dG6".
func StellarType(s *model.System) string { return stellarType(s) }
