package model

import "fmt"

// Galaxy holds the cluster-wide scalars the renderer needs.
type Galaxy struct {
	TurnNumber  int
	NumSpecies  int
	DNumSpecies int
	Radius      int
}

// Planet is one orbit within a star system.
type Planet struct {
	System           *System // owning system (resolved when the World is built)
	Orbit            int     // planet number within the system (1-based)
	TemperatureClass int
	PressureClass    int
	Special          int
	Gas              [4]int
	GasPercent       [4]int
	Diameter         int
	Gravity          int
	MiningDifficulty int // times 100 (the C "base" value, e.g. 206 -> MD 2.06)
	MdIncrease       int
	EconEfficiency   int
	Message          int
}

// System is a star system at a fixed set of coordinates.
type System struct {
	X, Y, Z    int
	Type       int // star type code; informational only for the renderer
	Color      int
	Size       int
	HomeSystem bool
	WormHere   bool
	WormX      int
	WormY      int
	WormZ      int
	Message    int
	// VisitedBy has a bit for each species that has visited the system. It
	// is derived from the species' visit events; World.RecordVisit is the
	// only way a turn may set a bit.
	VisitedBy [NumContactWords]uint32
	Planets   []*Planet // ordered by orbit
}

// Nampla is a named planet: a species' home world or a colony.
type Nampla struct {
	Name         string
	X, Y, Z, PN  int
	Status       int
	Hiding       int
	Hidden       int
	SiegeEff     int
	Shipyards    int
	IUsNeeded    int
	AUsNeeded    int
	AutoIUs      int
	AutoAUs      int
	IUsToInstall int
	AUsToInstall int
	MiBase       int
	MaBase       int
	PopUnits     int
	ItemQuantity [MaxItems]int
	UseOnAmbush  int
	Message      int
	Special      int

	Planet *Planet // the planet this colony sits on (resolved when built)
}

// Ship is a single vessel owned by a species.
type Ship struct {
	Name                string
	X, Y, Z, PN         int
	Status              int
	ShipType            int
	DestX, DestY, DestZ int
	JustJumped          int
	ArrivedViaWormhole  int
	Class               int
	Tonnage             int
	ItemQuantity        [MaxItems]int
	Age                 int
	RemainingCost       int
	LoadingPoint        int
	UnloadingPoint      int
	Special             int
}

// Species is one player's complete state.
type Species struct {
	ID               int // species number (1-based)
	Name             string
	GovtName         string
	GovtType         string
	X, Y, Z, PN      int
	RequiredGas      int
	RequiredGasMin   int
	RequiredGasMax   int
	NeutralGas       [6]int
	PoisonGas        [6]int
	AutoOrders       bool
	TechLevel        [6]int
	InitTechLevel    [6]int
	TechKnowledge    [6]int
	TechEps          [6]int
	HpOriginalBase   int
	EconUnits        int
	FleetCost        int
	FleetPercentCost int
	// Contact has a bit for each species this one has met. It is derived
	// from the species' contact events; World.RecordContact is the only way
	// a turn may set a bit.
	Contact    [NumContactWords]uint32
	Ally       [NumContactWords]uint32
	Enemy      [NumContactWords]uint32
	NumNamplas int
	NumShips   int
	Namplas    []*Nampla
	Ships      []*Ship

	// Log is the accumulated event log (spNN.log) for the current turn,
	// carried verbatim through ingest and prepended to the turn report.
	Log []byte
}

// Logf appends a formatted line (or fragment) to the species' event log for
// the turn. Phases write every log entry through it, so what they emit is
// what the report prepends.
func (sp *Species) Logf(format string, args ...any) {
	sp.Log = fmt.Appendf(sp.Log, format, args...)
}

// Location is a (species, coordinates) entry from the locations index, used by
// the report's "Aliens at ..." section.
type Location struct {
	S       int
	X, Y, Z int
}

// Transaction is an interspecies transaction: an event one phase records
// for a later phase of the same turn to act on, such as a siege or the
// economic units looted from a colony.
type Transaction struct {
	Type             int
	Donor, Recipient int // species numbers
	Value            int
	X, Y, Z, PN      int
	Number1          int
	Name1            string
	Number2          int
	Name2            string
	Number3          int
	Name3            string
}

// PlanetScan is one planet's observed attributes at the moment of a scan.
type PlanetScan struct {
	Orbit            int
	Diameter         int
	Gravity          int
	TemperatureClass int
	PressureClass    int
	MiningDifficulty int
	Gas              [4]int
	GasPercent       [4]int
}

// Planet returns a Planet populated with the observed attributes of ps,
// suitable for derived calculations such as life support needed.
func (ps PlanetScan) Planet() *Planet {
	return &Planet{
		Orbit:            ps.Orbit,
		Diameter:         ps.Diameter,
		Gravity:          ps.Gravity,
		TemperatureClass: ps.TemperatureClass,
		PressureClass:    ps.PressureClass,
		MiningDifficulty: ps.MiningDifficulty,
		Gas:              ps.Gas,
		GasPercent:       ps.GasPercent,
	}
}

// SystemScan is one system scan observation disclosed to a species on a turn.
type SystemScan struct {
	SpeciesID  int // 1-based species number
	X, Y, Z    int
	Turn       int // turn_no when disclosed
	Seq        int // per-turn sequence number
	NumPlanets int
	WormHere   bool
	Planets    []PlanetScan
}

// WormholeDest is a wormhole destination disclosed when a species traverses
// a natural wormhole on a turn.
type WormholeDest struct {
	SpeciesID           int // 1-based species number
	X, Y, Z             int
	Turn                int // turn_no when disclosed
	Seq                 int // per-turn sequence number
	DestX, DestY, DestZ int
}

// VisitSource says how a species first came to visit a star system.
type VisitSource string

// The ways a species first visits a star system.
const (
	VisitSetup    VisitSource = "setup"    // the species' home system, at setup
	VisitJump     VisitSource = "jump"     // a JUMP or PJUMP arrived
	VisitMishap   VisitSource = "mishap"   // a jump went astray and arrived elsewhere
	VisitMove     VisitSource = "move"     // a MOVE arrived
	VisitWormhole VisitSource = "wormhole" // a ship came out of a natural wormhole
	VisitOrder    VisitSource = "visited"  // a VISITED order
	VisitColony   VisitSource = "colony"   // a NAME order named a planet there
)

// SystemVisit records the turn a species first visited a star system. A
// species visits a system at most once: later arrivals record nothing.
type SystemVisit struct {
	SpeciesID int // 1-based species number
	X, Y, Z   int
	Turn      int // turn_no when the visit happened
	Seq       int // per-turn sequence number
	Source    VisitSource
}

// ContactSource says how a species first met another.
type ContactSource string

// The ways a species first meets another.
const (
	// ContactCombat: the species declared the other an enemy after it
	// surprise-attacked the species or one of its allies. fhc marks the
	// contact here, but only an ally can betray, and a species can ally only
	// one it has met, so through orders this never makes a first contact.
	ContactCombat ContactSource = "combat"
	// ContactSector: at the end of a turn the species could see the other
	// in a sector where both had a colony or a ship.
	ContactSector ContactSource = "sector"
)

// SpeciesContact records the turn a species first met another. A species
// meets another at most once: later meetings record nothing.
type SpeciesContact struct {
	SpeciesID int // 1-based species number of the species that met
	ContactID int // 1-based species number of the species it met
	Turn      int // turn_no when they met
	Seq       int // per-turn sequence number
	Source    ContactSource
	// ContactName is the met species' name. Reads fill it in from the
	// species' row; it is not stored with the event.
	ContactName string
}

// ObservationSource says how a species observed an alien colony or ship.
type ObservationSource string

// The ways a species observes aliens.
const (
	// ObservedInSector: at the end of a turn, in a sector where the species
	// has a colony or a ship (the report's "Aliens at" section).
	ObservedInSector ObservationSource = "sector"
	// ObservedByTelescope: a TELESCOPE order of one of its starbases.
	ObservedByTelescope ObservationSource = "telescope"
)

// AlienColonySeen is an alien colony a species observed during a turn, with
// only what the observation disclosed, copied as it was then.
type AlienColonySeen struct {
	SpeciesID int // observer's 1-based species number
	Turn      int // turn_no when observed
	Seq       int // per-turn sequence number, shared with AlienShipSeen
	Source    ObservationSource
	X, Y, Z   int
	PN        int
	AlienID   int    // the alien's species number; species scopes show it only once met
	AlienName string // the alien's species name, as disclosed
	Name      string // the colony's name
	Kind      string // "home", "mining", "resort", "colony" or "planet"
	EconBase  int    // approximate economic base, as the report rounds it
	// HasEconBase is false when the colony has no economic base at all,
	// which the report words differently from a base that rounds to 0.
	HasEconBase bool
	// Shared is set when the observer has a populated colony on the same
	// planet, which discloses PDs and Shipyards (sector sightings only).
	Shared    bool
	PDs       int
	Shipyards int
	Hidden    bool // the colony is hiding (shown only when Shared)
}

// AlienShipSeen is an alien ship a species observed during a turn, with only
// what the observation disclosed, copied as it was then.
type AlienShipSeen struct {
	SpeciesID int // observer's 1-based species number
	Turn      int // turn_no when observed
	Seq       int // per-turn sequence number, shared with AlienColonySeen
	Source    ObservationSource
	X, Y, Z   int
	AlienID   int // the alien's species number; species scopes show it only once met
	// AlienName is the alien's species name, or "" when Distorted.
	AlienName string
	// Distorted is set when field distorters hide the ship's identity; the
	// observer then sees DistortedNo instead of the species.
	Distorted   bool
	DistortedNo int
	Name        string // ship name, or "" when Distorted
	Designation string // the ship as the report or the order printed it
	Class       int
	Tonnage     int
	ShipType    int
	Status      int
	PN          int
	Age         int
	AgeKnown    bool // false when Distorted or under construction
	GTs         int  // gravitic telescope units a telescope saw on a starbase
}

// TelescopeNotice records that one of a species' ships detected an alien
// gravitic telescope operating at x y z: where it was, not whose.
type TelescopeNotice struct {
	SpeciesID int // 1-based number of the species told
	Turn      int // turn_no when it was told
	Seq       int // per-turn sequence number
	ShipName  string
	X, Y, Z   int
}

// MessageReceived records a message a species received from another, as
// finish delivered it to its log.
type MessageReceived struct {
	SpeciesID  int // 1-based number of the recipient
	Turn       int // turn_no when it was delivered
	Seq        int // per-turn sequence number
	SenderID   int // the sender's species number; species scopes show it only once met
	SenderName string
	// Text is the message as delivered, or "" when the C engine's message
	// file was missing.
	Text string
}

// World is the complete game state assembled in memory for rendering.
type World struct {
	Galaxy    Galaxy
	Systems   []*System
	Species   []*Species
	Locations []Location
	// Transactions are the interspecies transactions (fhc's
	// interspecies.dat).
	Transactions []Transaction
	// SystemScans are the scan observations disclosed during the current turn.
	SystemScans []SystemScan
	// WormholeDests are the wormhole destination disclosures recorded during
	// the current turn.
	WormholeDests []WormholeDest
	// SystemVisits are the first visits recorded during the current turn.
	// System.VisitedBy is derived from them and from earlier turns' visits;
	// change it only through RecordVisit.
	SystemVisits []SystemVisit
	// SpeciesContacts are the first contacts recorded during the current
	// turn. Species.Contact is derived from them and from earlier turns'
	// contacts; change it only through RecordContact.
	SpeciesContacts []SpeciesContact
	// AlienColoniesSeen and AlienShipsSeen are the alien observations
	// recorded during the current turn, in one sequence (Seq).
	AlienColoniesSeen []AlienColonySeen
	AlienShipsSeen    []AlienShipSeen
	// TelescopeNotices are the telescope detection notices recorded
	// during the current turn.
	TelescopeNotices []TelescopeNotice
	// MessagesReceived are the messages delivered during the current turn.
	MessagesReceived []MessageReceived
	// Messages holds the text of the messages species have sent, keyed by
	// the message number their MessageToSpecies transaction carries (fhc's
	// m<number>.msg files, which it never deletes). A new message must not
	// reuse a number.
	Messages map[int]string
	// HomeSystemTemplates holds the planets a new species' home system gets,
	// keyed by the number of planets in the system (3 to 9): fhc's
	// homesystem<N>.dat files. Each planet's Orbit is set and its System is
	// nil. Setup uses them; turns do not.
	HomeSystemTemplates map[int][]*Planet
}

// Resolve links cross-references that are derived rather than stored: each
// nampla's owning planet and (implicitly) each species' home planet. Call it
// once after loading or building a World.
func (w *World) Resolve() {
	index := make(map[[3]int]*System, len(w.Systems))
	for _, s := range w.Systems {
		index[[3]int{s.X, s.Y, s.Z}] = s
	}
	for _, sp := range w.Species {
		for _, np := range sp.Namplas {
			np.Planet = planetAt(index, np.X, np.Y, np.Z, np.PN)
		}
	}
}

// planetAt returns the planet at the given coordinates and orbit, or nil.
func planetAt(index map[[3]int]*System, x, y, z, orbit int) *Planet {
	s := index[[3]int{x, y, z}]
	if s == nil {
		return nil
	}
	for _, p := range s.Planets {
		if p.Orbit == orbit {
			return p
		}
	}
	return nil
}

// SpeciesByNumber returns the species with the given 1-based number, or nil.
func (w *World) SpeciesByNumber(n int) *Species {
	for _, sp := range w.Species {
		if sp.ID == n {
			return sp
		}
	}
	return nil
}

// HomePlanet returns the species' home planet (the planet of its first nampla),
// mirroring the C engine's planet_base[nampla1_base[0].planet_index].
func (s *Species) HomePlanet() *Planet {
	if len(s.Namplas) == 0 {
		return nil
	}
	return s.Namplas[0].Planet
}

// ContactBit reports whether the given 0-based species index bit is set in a
// contact/ally/enemy bitfield.
func ContactBit(bits [NumContactWords]uint32, spIndex int) bool {
	return bits[spIndex/32]&(uint32(1)<<(uint(spIndex)%32)) != 0
}

// RecordVisit marks s visited by species speciesID on turn. The first visit
// sets the species' bit in s.VisitedBy and appends a SystemVisit; a later one
// changes nothing. It reports whether this was the first visit.
func (w *World) RecordVisit(speciesID, turn int, s *System, src VisitSource) bool {
	if ContactBit(s.VisitedBy, speciesID-1) {
		return false
	}
	SetSpeciesBit(&s.VisitedBy, speciesID)
	w.SystemVisits = append(w.SystemVisits, SystemVisit{
		SpeciesID: speciesID, X: s.X, Y: s.Y, Z: s.Z, Turn: turn, Seq: len(w.SystemVisits), Source: src,
	})
	return true
}

// RecordContact marks species contactID met by sp on turn. The first meeting
// sets the bit in sp.Contact and appends a SpeciesContact; a later one
// changes nothing. It reports whether this was the first meeting.
func (w *World) RecordContact(sp *Species, contactID, turn int, src ContactSource) bool {
	if ContactBit(sp.Contact, contactID-1) {
		return false
	}
	SetSpeciesBit(&sp.Contact, contactID)
	w.SpeciesContacts = append(w.SpeciesContacts, SpeciesContact{
		SpeciesID: sp.ID, ContactID: contactID, Turn: turn, Seq: len(w.SpeciesContacts), Source: src,
	})
	return true
}

// nextAlienSeq returns the next sequence number of the turn's alien
// observations, which colonies and ships share so that their order is kept.
func (w *World) nextAlienSeq() int {
	return len(w.AlienColoniesSeen) + len(w.AlienShipsSeen)
}

// RecordColonySeen appends an alien colony observation, numbering it.
func (w *World) RecordColonySeen(c AlienColonySeen) AlienColonySeen {
	c.Seq = w.nextAlienSeq()
	w.AlienColoniesSeen = append(w.AlienColoniesSeen, c)
	return c
}

// RecordShipSeen appends an alien ship observation, numbering it.
func (w *World) RecordShipSeen(sh AlienShipSeen) AlienShipSeen {
	sh.Seq = w.nextAlienSeq()
	w.AlienShipsSeen = append(w.AlienShipsSeen, sh)
	return sh
}

// RecordTelescopeNotice appends a telescope detection notice, numbering it.
func (w *World) RecordTelescopeNotice(n TelescopeNotice) {
	n.Seq = len(w.TelescopeNotices)
	w.TelescopeNotices = append(w.TelescopeNotices, n)
}

// RecordMessageReceived appends a received message, numbering it, and
// returns it as recorded.
func (w *World) RecordMessageReceived(m MessageReceived) MessageReceived {
	m.Seq = len(w.MessagesReceived)
	w.MessagesReceived = append(w.MessagesReceived, m)
	return m
}

// SetSpeciesBit sets the bit for a 1-based species number in a bitfield.
func SetSpeciesBit(bits *[NumContactWords]uint32, speciesNumber int) {
	idx := speciesNumber - 1
	bits[idx/32] |= uint32(1) << (uint(idx) % 32)
}
