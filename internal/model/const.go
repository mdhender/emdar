// Package model defines the idiomatic Go domain model for the fh engine.
//
// This package uses idiomatic Go naming and holds no package-level mutable
// game state. The constants and
// lookup tables below mirror the values the C engine uses when it renders
// player reports, so the fh renderer can reproduce them byte-for-byte.
package model

// MaxItems is the number of distinct item types a planet or ship can carry.
const MaxItems = 38

// Item indices (the subset fh uses; mirrors item.h).
const (
	RM  = 0  // Raw Material Units.
	PD  = 1  // Planetary Defense Units.
	SU  = 2  // Starbase Units.
	DR  = 3  // Damage Repair Units.
	CU  = 4  // Colonist Units.
	IU  = 5  // Colonial Mining Units.
	AU  = 6  // Colonial Manufacturing Units.
	FS  = 7  // Fail-Safe Jump Units.
	JP  = 8  // Jump Portal Units.
	FM  = 9  // Forced Misjump Units.
	FJ  = 10 // Forced Jump Units.
	GT  = 11 // Gravitic Telescope Units.
	FD  = 12 // Field Distortion Units.
	TP  = 13 // Terraforming Plants.
	GW  = 14 // Germ Warfare Bombs.
	SG1 = 15 // Mark-1 Shield Generators; SG2 to SG9 follow.
	SG6 = 20 // Mark-6 Shield Generators.
	SG9 = 23 // Mark-9 Shield Generators.
	GU1 = 24 // Mark-1 Gun Units; GU2 to GU9 follow.
	GU9 = 32 // Mark-9 Gun Units.
)

// Tech level indices (mirrors species.h).
const (
	MI = 0 // Mining.
	MA = 1 // Manufacturing.
	ML = 2 // Military.
	GV = 3 // Gravitics.
	LS = 4 // Life Support.
	BI = 5 // Biology.
)

// Named-planet status bits (mirrors nampla.h). Logically ORed together.
const (
	HomePlanet      = 1
	Colony          = 2
	Populated       = 8
	MiningColony    = 16
	ResortColony    = 32
	DisbandedColony = 64
)

// Ship classes (the subset fh uses; mirrors ship.h).
const (
	CS = 6  // Strike Cruiser.
	BA = 16 // Starbase.
	TR = 17 // Transport.
)

// Ship types (mirrors ship.h).
const (
	FTL      = 0
	SubLight = 1
	Starbase = 2
)

// Ship status codes (mirrors ship.h).
const (
	UnderConstruction = 0
	OnSurface         = 1
	InOrbit           = 2
	InDeepSpace       = 3
	JumpedInCombat    = 4
	ForcedJump        = 5
)

// Interspecies transaction types (the subset fh uses; mirrors const.h).
const (
	EUTransfer               = 1  // Economic units one species sends another.
	MessageToSpecies         = 2  // A message one species sends another.
	BesiegePlanet            = 3  // A siege of a colony: who besieges whom, and with which ship.
	SiegeEUTransfer          = 4  // Economic units a besieger takes from a besieged colony's production.
	DetectionDuringSiege     = 6  // A besieger detects a landing or transfer at a besieged colony.
	ShipMishap               = 7  // A jump went wrong: a fail-safe unit was used, or the ship mis-jumped or self-destructed; or a ship was intercepted.
	Assimilation             = 8  // A besieged colony taken over by the species that besieged it.
	InterspeciesConstruction = 9  // Items or a ship one species built for another.
	TelescopeDetection       = 10 // An alien ship noticed that a gravitic telescope observed it.
	AlienJumpPortalUsage     = 11 // A ship jumped through another species' jump portal.
	KnowledgeTransfer        = 12 // A species teaches another one of its technologies, up to a level.
	LandingRequest           = 13 // A ship asks to land on another species' colony.
	LootingEUTransfer        = 14 // Economic units looted from a colony wiped out by germ warfare.
)

// Gas codes (mirrors const.h); GasString holds their symbols.
const (
	H2  = 1
	CH4 = 2
	HE  = 3
	NH3 = 4
	N2  = 5
	CO2 = 6
	O2  = 7
	HCl = 8
	Cl2 = 9
	F2  = 10
	H2O = 11
	SO2 = 12
	H2S = 13
)

// Star types and the reddest star color (mirrors const.h).
const (
	MainSequence = 3
	Giant        = 4
	Red          = 7
)

// HomePlanetPopulation is the population of a new species' home planet
// (const.h's HP_AVAILABLE_POP).
const HomePlanetPopulation = 1500

// MaxSpecies and the derived contact-bitfield word count mirror const.h.
const (
	MaxSpecies      = 100
	NumContactWords = ((MaxSpecies - 1) / 32) + 1
)

// ItemAbbr holds the two/three-letter code for each item type.
var ItemAbbr = [MaxItems]string{
	"RM", "PD", "SU", "DR", "CU", "IU", "AU", "FS",
	"JP", "FM", "FJ", "GT", "FD", "TP", "GW", "SG1",
	"SG2", "SG3", "SG4", "SG5", "SG6", "SG7", "SG8", "SG9",
	"GU1", "GU2", "GU3", "GU4", "GU5", "GU6", "GU7", "GU8",
	"GU9", "X1", "X2", "X3", "X4", "X5",
}

// ItemCarryCapacity is the cargo capacity each item consumes.
var ItemCarryCapacity = [MaxItems]int{
	1, 3, 20, 1, 1, 1, 1, 1,
	10, 5, 5, 20, 1, 100, 100, 5,
	10, 15, 20, 25, 30, 35, 40, 45,
	5, 10, 15, 20, 25, 30, 35, 40,
	45, 9999, 9999, 9999, 9999, 9999,
}

// ItemCost is the cost of one unit of each item type.
var ItemCost = [MaxItems]int{
	1, 1, 110, 50, 1, 1, 1, 25,
	100, 100, 125, 500, 50, 50000, 1000, 250,
	500, 750, 1000, 1250, 1500, 1750, 2000, 2250,
	250, 500, 750, 1000, 1250, 1500, 1750, 2000,
	2250, 9999, 9999, 9999, 9999, 9999,
}

// ItemCriticalTech is the technology each item needs; the X items name
// none (99).
var ItemCriticalTech = [MaxItems]int{
	MI, ML, MA, MA, LS, MI, MA, GV,
	GV, GV, GV, GV, LS, BI, BI, LS,
	LS, LS, LS, LS, LS, LS, LS, LS,
	ML, ML, ML, ML, ML, ML, ML, ML,
	ML, 99, 99, 99, 99, 99,
}

// ItemTechRequirement is the level of its critical technology each item
// needs.
var ItemTechRequirement = [MaxItems]int{
	1, 1, 20, 30, 1, 1, 1, 20,
	25, 30, 40, 50, 20, 40, 50, 10,
	20, 30, 40, 50, 60, 70, 80, 90,
	10, 20, 30, 40, 50, 60, 70, 80,
	90, 999, 999, 999, 999, 999,
}

// ItemName holds the singular display name for each item type.
var ItemName = [MaxItems]string{
	"Raw Material Unit",
	"Planetary Defense Unit",
	"Starbase Unit",
	"Damage Repair Unit",
	"Colonist Unit",
	"Colonial Mining Unit",
	"Colonial Manufacturing Unit",
	"Fail-Safe Jump Unit",
	"Jump Portal Unit",
	"Forced Misjump Unit",
	"Forced Jump Unit",
	"Gravitic Telescope Unit",
	"Field Distortion Unit",
	"Terraforming Plant",
	"Germ Warfare Bomb",
	"Mark-1 Shield Generator",
	"Mark-2 Shield Generator",
	"Mark-3 Shield Generator",
	"Mark-4 Shield Generator",
	"Mark-5 Shield Generator",
	"Mark-6 Shield Generator",
	"Mark-7 Shield Generator",
	"Mark-8 Shield Generator",
	"Mark-9 Shield Generator",
	"Mark-1 Gun Unit",
	"Mark-2 Gun Unit",
	"Mark-3 Gun Unit",
	"Mark-4 Gun Unit",
	"Mark-5 Gun Unit",
	"Mark-6 Gun Unit",
	"Mark-7 Gun Unit",
	"Mark-8 Gun Unit",
	"Mark-9 Gun Unit",
	"X1 Unit",
	"X2 Unit",
	"X3 Unit",
	"X4 Unit",
	"X5 Unit",
}

// ShipAbbr holds the class code for each ship class index.
var ShipAbbr = [18]string{
	"PB", "CT", "ES", "FF", "DD", "CL", "CS",
	"CA", "CC", "BC", "BS", "DN", "SD", "BM",
	"BW", "BR", "BA", "TR",
}

// ShipTonnage is the tonnage (in 10k-ton units) for each ship class index.
var ShipTonnage = [18]int{
	1, 2, 5, 10, 15, 20, 25,
	30, 35, 40, 45, 50, 55, 60,
	65, 70, 1, 1,
}

// ShipCost is the cost of each ship class; for transports and starbases it
// is the cost per 10k tons.
var ShipCost = [18]int{
	100, 200, 500, 1000, 1500, 2000, 2500,
	3000, 3500, 4000, 4500, 5000, 5500, 6000,
	6500, 7000, 100, 100,
}

// ShipType maps a ship's drive type to the suffix used in its name.
var ShipType = [3]string{"", "S", "S"}

// TechName holds the full display name for each tech discipline.
var TechName = [6]string{
	"Mining",
	"Manufacturing",
	"Military",
	"Gravitics",
	"Life Support",
	"Biology",
}

// GasString maps a gas code (0..13) to its display symbol; index 0 is blank.
var GasString = [14]string{
	"   ", "H2", "CH4", "He", "NH3", "N2", "CO2",
	"O2", "HCl", "Cl2", "F2", "H2O", "SO2", "H2S",
}
