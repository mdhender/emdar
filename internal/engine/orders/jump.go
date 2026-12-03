package orders

// The jump section's orders. JUMP, PJUMP, MOVE and WORMHOLE start with a
// ship, after which the phase reads the destination (and for PJUMP the
// starbase), so they parse into a ShipOrder; see predeparture.go.

// VisitedOrder is a VISITED order: mark a star system as visited, so the
// species' reports list its planets.
//
//	VISITED x y z
type VisitedOrder struct {
	// Location holds the coordinates. A planet number, if given, must
	// exist at the star; the phase checks it.
	Location LocationRef
}

// Verb returns Visited.
func (VisitedOrder) Verb() Verb { return Visited }

// LastValue returns the last number the order read.
func (o VisitedOrder) LastValue() (int, bool) { return o.Location.LastValue() }

// parseVisited parses a VISITED order. A planet name is refused whether or
// not it names one of the species' planets.
// fhc: do_VISITED_command, up to get_location.
func parseVisited(c Command) (Order, error) {
	o := VisitedOrder{Location: c.Scanner().Location()}
	if !o.Location.Coords || !o.Location.Valid() {
		return o, ignored(c, "Invalid coordinates in VISITED command.")
	}
	return o, nil
}
