package orders

// The pre-departure section's orders, and the parts of them the post-arrival
// section shares (DEEP, DESTROY, LAND, NAME, ORBIT, REPAIR, SCAN, SEND,
// TRANSFER). ALLY, ENEMY, NEUTRAL and MESSAGE are in declare.go and
// message.go.
//
// The C engine reads these orders while it looks up the names in them, and
// where a name ends depends on which of its readings (see NameRef) matches
// a ship or planet in the game. So for an order whose later arguments follow
// a name (BASE, DEEP, LAND, ORBIT, REPAIR, TRANSFER), the parser reads the
// arguments up to that name, and the phase resolves the name and continues
// reading from where the matching reading ends. When the lookup fails, these
// orders try again once on the line as FixSeparator repairs it, starting at
// the order's Fix position.
//
// The C engine keeps the last number it read in a global that later orders
// can see (REPAIR reads it). Orders that read numbers report the last one
// with LastValue, even when they are rejected.

// LocationRef is a reference to a place, as the C engine's get_location
// reads it: either coordinates "x y z [planet]" or the name of one of the
// species' named planets, with an optional "PL".
type LocationRef struct {
	// Coords is set when the reference starts with a number.
	Coords bool
	// X, Y, Z and PN are the coordinates and planet number. N is how many
	// of them were read; fewer than 3 makes the coordinates invalid, and
	// PN is 0 when only 3 were read.
	X, Y, Z, PN int
	N           int
	// Name is the planet name when Coords is not set.
	Name NameRef
}

// Valid reports whether coordinates have at least x, y and z. A named
// planet is resolved by the phase.
func (l LocationRef) Valid() bool { return !l.Coords || l.N >= 3 }

// LastValue returns the last number the reference read.
func (l LocationRef) LastValue() (int, bool) {
	if !l.Coords || l.N == 0 {
		return 0, false
	}
	return [4]int{l.X, l.Y, l.Z, l.PN}[l.N-1], true
}

// Location reads a reference to a place. For a named planet it leaves the
// position after the Name reading of the reference, like NameRef.
// fhc: the parsing half of get_location.
func (s *Scanner) Location() LocationRef {
	var l LocationRef
	s.SkipWhitespace()
	for _, p := range []*int{&l.X, &l.Y, &l.Z, &l.PN} {
		v, ok := s.Value()
		if !ok {
			break
		}
		*p = v
		l.N++
	}
	if l.N == 0 {
		l.Name = s.NameRef()
		return l
	}
	l.Coords = true
	return l
}

// ValueReader is an order that reads numbers. The phase keeps the last
// number read, as the C engine's global does.
type ValueReader interface {
	LastValue() (int, bool)
}

// lastOf returns the last of the values read, if any.
func lastOf(v ...int) (int, bool) {
	if len(v) == 0 {
		return 0, false
	}
	return v[len(v)-1], true
}

// ShipOrder is an order that names one of the species' ships and nothing
// else the parser can read: DEEP, DESTROY, SCAN and UNLOAD; LAND and ORBIT,
// whose planet the phase reads after resolving the ship; and the jump
// section's JUMP, PJUMP, MOVE and WORMHOLE, whose destination (and for
// PJUMP, starbase) the phase reads after it; and the production section's
// UPGRADE, whose amount the phase reads after it.
//
//	DEEP ship
//	DESTROY ship
//	LAND ship [planet]
//	ORBIT ship [planet]
//	SCAN ship
//	UNLOAD ship
//	JUMP ship, x y z [planet]    or    JUMP ship, PL name
//	PJUMP ship, x y z [planet], BA starbase    (or PL name)
//	MOVE ship, x y z
//	WORMHOLE ship [, PL name]
//	UPGRADE ship [, amount]
type ShipOrder struct {
	Kind Verb
	Ship NameRef
	// Fix is where the order is read again after FixSeparator, for every
	// verb but DESTROY, SCAN and UNLOAD, when the ship is not found.
	Fix int
}

// Verb returns the order's verb.
func (o ShipOrder) Verb() Verb { return o.Kind }

// parseShipOrder returns the parser for an order that starts with a ship.
// fhc: do_DEEP_command, do_DESTROY_command, do_LAND_command,
// do_ORBIT_command, do_SCAN_command and do_UNLOAD_command, up to get_ship.
func parseShipOrder(v Verb) ParseFunc {
	return func(c Command) (Order, error) {
		sc := c.Scanner()
		return ShipOrder{Kind: v, Fix: c.Args, Ship: sc.NameRef()}, nil
	}
}

// RepairOrder is a REPAIR order: repair one ship with damage repair units
// it carries, or pool the units of every ship in a sector and repair the
// most damaged ships first.
//
//	REPAIR ship [units]
//	REPAIR x y z [age]
//
// For a ship, the phase reads the optional number of units after resolving
// it; 0 means every unit the ship has. For a pool, age is the age to bring
// the ships down to.
type RepairOrder struct {
	// Pool is set for a sector. The C engine reads y and z even when they
	// are missing, keeping the previous number; X, Y and Z hold what it
	// uses.
	Pool    bool
	X, Y, Z int
	Age     int
	// HasAge is set when an age was given.
	HasAge bool
	// Ship and Fix are as in ShipOrder, when Pool is not set.
	Ship NameRef
	Fix  int
}

// Verb returns Repair.
func (RepairOrder) Verb() Verb { return Repair }

// LastValue returns the last number the order read.
func (o RepairOrder) LastValue() (int, bool) {
	if !o.Pool {
		return 0, false
	}
	if o.HasAge {
		return o.Age, true
	}
	return o.Z, true
}

// parseRepair parses a REPAIR order.
// fhc: do_REPAIR_command, up to get_ship.
func parseRepair(c Command) (Order, error) {
	sc := c.Scanner()
	if x, ok := sc.Value(); ok {
		o := RepairOrder{Pool: true, X: x, Y: x}
		if y, ok := sc.Value(); ok {
			o.Y = y
		}
		o.Z = o.Y
		if z, ok := sc.Value(); ok {
			o.Z = z
		}
		o.Age, o.HasAge = sc.Value()
		return o, nil
	}
	fix := sc.Pos()
	return RepairOrder{Ship: sc.NameRef(), Fix: fix}, nil
}

// BaseOrder is a BASE order: build or enlarge a starbase with starbase
// units from a ship or planet.
//
//	BASE units source BA name
//
// Units 0 or left out means every unit the source has, up to the largest
// starbase the species can build. The source and the starbase's name follow
// at Rest; the phase reads them.
type BaseOrder struct {
	Count    int
	HasCount bool
	// Rest is where the source starts, and where FixSeparator is applied
	// when the source is not found.
	Rest int
}

// Verb returns Base.
func (BaseOrder) Verb() Verb { return Base }

// LastValue returns the number of units, which the C engine sets to 0 when
// it is left out.
func (o BaseOrder) LastValue() (int, bool) { return o.Count, true }

// parseBase parses a BASE order.
// fhc: do_BASE_command, up to get_transfer_point.
func parseBase(c Command) (Order, error) {
	sc := c.Scanner()
	n, ok := sc.Value()
	o := BaseOrder{Count: n, HasCount: ok, Rest: sc.Pos()}
	if n < 0 {
		return o, ignored(c, "Invalid SU count in BASE command.")
	}
	return o, nil
}

// itemClass reads an item class for TRANSFER and INSTALL, taking "MI" for
// IU and "MA" for AU, as players sometimes write.
func itemClass(sc *Scanner) (int, bool) {
	a := sc.ClassAbbr()
	switch {
	case a.Kind == AbbrItem:
		return a.Index, true
	case a.Kind == AbbrTech && a.Index == 0:
		return iuIndex, true
	case a.Kind == AbbrTech && a.Index == 1:
		return auIndex, true
	}
	return 0, false
}

// The item indices INSTALL accepts.
const (
	iuIndex = 5
	auIndex = 6
)

// TransferOrder is a TRANSFER order: move items between ships and planets
// in the same sector.
//
//	TRANSFER count item source destination
//
// A count of 0 means as many as the source has and the destination can
// carry. The source may be left out when it is obvious. The source and
// destination follow at Rest; the phase reads them.
type TransferOrder struct {
	Count int
	Item  int
	// Rest is where the source starts, and where FixSeparator is applied
	// when the source is not found.
	Rest int
}

// Verb returns Transfer.
func (TransferOrder) Verb() Verb { return Transfer }

// LastValue returns the count.
func (o TransferOrder) LastValue() (int, bool) { return o.Count, true }

// parseTransfer parses a TRANSFER order. A refused order with a count
// returns it, for LastValue.
// fhc: do_TRANSFER_command, up to get_transfer_point.
func parseTransfer(c Command) (Order, error) {
	sc := c.Scanner()
	n, ok := sc.Value()
	if !ok {
		return nil, ignored(c, "Invalid item count in TRANSFER command.")
	}
	o := TransferOrder{Count: n}
	if n < 0 {
		return o, ignored(c, "Invalid item count in TRANSFER command.")
	}
	item, ok := itemClass(sc)
	if !ok {
		return o, ignored(c, "Invalid item class!")
	}
	o.Item, o.Rest = item, sc.Pos()
	return o, nil
}

// InstallOrder is an INSTALL order: colonists start installing mining or
// manufacturing units on a planet.
//
//	INSTALL count item planet    or    INSTALL planet
//
// Item is IU or AU. Without a count, every IU and then every AU the
// colonists can install; a count of 0 means every unit of the item.
type InstallOrder struct {
	All    bool
	Count  int
	Item   int
	Planet LocationRef
}

// Verb returns Install.
func (InstallOrder) Verb() Verb { return Install }

// LastValue returns the last number the order read.
func (o InstallOrder) LastValue() (int, bool) {
	if v, ok := o.Planet.LastValue(); ok {
		return v, true
	}
	if o.All {
		return 0, false
	}
	return o.Count, true
}

// parseInstall parses an INSTALL order.
// fhc: do_INSTALL_command, up to get_location.
func parseInstall(c Command) (Order, error) {
	sc := c.Scanner()
	n, ok := sc.Value()
	if !ok {
		return InstallOrder{All: true, Item: iuIndex, Planet: sc.Location()}, nil
	}
	o := InstallOrder{Count: n}
	if n < 0 {
		return o, ignored(c, "Invalid item count in INSTALL command.")
	}
	item, ok := itemClass(sc)
	if !ok || (item != iuIndex && item != auIndex) {
		return o, ignored(c, "Invalid item class!")
	}
	o.Item, o.Planet = item, sc.Location()
	return o, nil
}

// SendOrder is a SEND order: give economic units to another species.
//
//	SEND count SP name
//
// A count of 0 means every unit the species has.
type SendOrder struct {
	Count int
	// To names the species. The "SP" is optional.
	To NameRef
}

// Verb returns Send.
func (SendOrder) Verb() Verb { return Send }

// LastValue returns the count.
func (o SendOrder) LastValue() (int, bool) { return o.Count, true }

// parseSend parses a SEND order.
// fhc: do_SEND_command.
func parseSend(c Command) (Order, error) {
	sc := c.Scanner()
	n, ok := sc.Value()
	if !ok {
		return nil, ignored(c, "Invalid item count in SEND command.")
	}
	if n < 0 {
		return SendOrder{Count: n}, ignored(c, "Invalid item count in SEND command.")
	}
	return SendOrder{Count: n, To: sc.NameRef()}, nil
}

// DisbandOrder is a DISBAND order: give up a colony.
//
//	DISBAND planet
type DisbandOrder struct {
	Planet LocationRef
}

// Verb returns Disband.
func (DisbandOrder) Verb() Verb { return Disband }

// LastValue returns the last number the order read.
func (o DisbandOrder) LastValue() (int, bool) { return o.Planet.LastValue() }

// parseDisband parses a DISBAND order.
// fhc: do_DISBAND_command.
func parseDisband(c Command) (Order, error) {
	return DisbandOrder{Planet: c.Scanner().Location()}, nil
}

// NameOrder is a NAME order: give a name to a planet, which makes it one of
// the species' named planets.
//
//	NAME x y z planet PL name
//
// The "PL" may be left out or misspelled. The phase checks that the planet
// exists before it checks the name, so an empty Name is not refused here.
type NameOrder struct {
	Location LocationRef
	Name     string
}

// Verb returns Name.
func (NameOrder) Verb() Verb { return Name }

// LastValue returns the last number the order read.
func (o NameOrder) LastValue() (int, bool) { return o.Location.LastValue() }

// parseName parses a NAME order. Anything but coordinates with a planet
// number is refused: a named planet already has a name.
// fhc: do_NAME_command.
func parseName(c Command) (Order, error) {
	sc := c.Scanner()
	o := NameOrder{Location: sc.Location()}
	if !o.Location.Coords || !o.Location.Valid() || o.Location.PN == 0 {
		return o, ignored(c, "Invalid coordinates in NAME command.")
	}
	sc.SkipWhitespace()
	start := sc.Pos()
	if sc.ClassAbbr().Kind != AbbrPlanet {
		// "PT" or "PN" is a misspelled PL; anything else is part of the
		// name.
		if toupper(sc.at(start)) != 'P' || isalnum(sc.at(start+2)) {
			sc.SetPos(start)
		}
	}
	o.Name = sc.Name()
	return o, nil
}
