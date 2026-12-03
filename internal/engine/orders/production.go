package orders

// The production section's orders. ALLY, ENEMY and NEUTRAL are in
// declare.go; AMBUSH, INTERCEPT and HIDE in combat.go.
//
// Every order but ALLY, ENEMY and NEUTRAL spends from the planet that the
// last PRODUCTION order named, so the phase refuses them with "Missing
// PRODUCTION order!" before it looks at what the parser refused.

// ProductionOrder is a PRODUCTION order: it ends production on the planet
// before and starts it on the named one.
//
//	PRODUCTION PL name
//
// The phase ends production on the planet before even when the order is
// refused.
type ProductionOrder struct {
	Planet string
}

// Verb returns Production.
func (ProductionOrder) Verb() Verb { return Production }

// parseProduction parses a PRODUCTION order. The "PL" is required.
// fhc: do_PRODUCTION_command.
func parseProduction(c Command) (Order, error) {
	sc := c.Scanner()
	if sc.ClassAbbr().Kind != AbbrPlanet {
		return ProductionOrder{}, ignored(c, "Invalid planet name in PRODUCTION command.")
	}
	return ProductionOrder{Planet: sc.Name()}, nil
}

// BuildOrder is a BUILD, CONTINUE, IBUILD or ICONTINUE order: build items,
// or build a ship or enlarge a starbase, with the producing planet's funds;
// IBUILD and ICONTINUE build them for another species.
//
//	BUILD count item [destination]
//	BUILD class name [, amount]
//	CONTINUE class name [, amount]
//	IBUILD SP species, count item
//	IBUILD SP species, class name [, amount]
//	ICONTINUE SP species, class name [, amount]
//
// A count of 0 means as many as the balance pays for; an amount of 0 means
// the whole balance. CONTINUE looks the ship up first, so its ship is read
// by the phase from Args.Rest. For IBUILD and ICONTINUE the arguments
// follow the species, whose name ends where the reading that matches a
// species ends: the phase resolves it and reads them with ReadBuildArgs.
type BuildOrder struct {
	Kind Verb // Build, Continue, Ibuild or Icontinue
	// Species names the species to build for, and Fix is where its name
	// starts, for IBUILD and ICONTINUE.
	Species NameRef
	Fix     int
	// Args are the arguments of BUILD and CONTINUE.
	Args BuildArgs
}

// Verb returns the order's verb.
func (o BuildOrder) Verb() Verb { return o.Kind }

// Interspecies reports whether the order builds for another species.
func (o BuildOrder) Interspecies() bool { return o.Kind == Ibuild || o.Kind == Icontinue }

// Continuing reports whether the order continues building a ship.
func (o BuildOrder) Continuing() bool { return o.Kind == Continue || o.Kind == Icontinue }

// LastValue returns the last number the order read.
func (o BuildOrder) LastValue() (int, bool) {
	if o.Interspecies() {
		return 0, false
	}
	return o.Args.LastValue()
}

// BuildArgs are the arguments of a build order after the species.
type BuildArgs struct {
	// Items is set when the order builds Count units of Item; Rest is
	// then where an optional destination starts.
	Items bool
	Count int
	Item  int
	// Otherwise the order builds a ship that starts at Rest. Ship is its
	// reading as a new ship, read unless the order continues one.
	Rest int
	Ship ShipSpec
}

// LastValue returns the last number the arguments read.
func (a BuildArgs) LastValue() (int, bool) {
	if a.Items {
		return a.Count, true
	}
	return a.Ship.Cost, a.Ship.HasCost
}

// ShipSpec is a ship to build: its class, its name, and the amount to
// spend on it if one is given.
type ShipSpec struct {
	Class   Abbr
	Name    string
	Cost    int
	HasCost bool
}

// ReadBuildArgs reads a build order's arguments from sc: a count and an
// item class, or a ship. It reads the ship as a new one unless continuing
// is set. It returns the reason the C engine refuses the arguments, or "".
// fhc: do_BUILD_command, after the species.
func ReadBuildArgs(sc *Scanner, continuing bool) (BuildArgs, string) {
	var a BuildArgs
	if n, ok := sc.Value(); ok {
		a.Items, a.Count = true, n
		item, ok := buildItem(sc)
		if !ok {
			return a, "Invalid item class."
		}
		a.Item, a.Rest = item, sc.Pos()
		return a, ""
	}
	a.Rest = sc.Pos()
	if continuing {
		return a, ""
	}
	s, reason := ReadShipSpec(sc)
	a.Ship = s
	return a, reason
}

// buildItem reads the item class of a BUILD order, taking "MI" for IU and
// "MA" for AU. Raw material units cannot be built.
func buildItem(sc *Scanner) (int, bool) {
	a := sc.ClassAbbr()
	if a.Kind == AbbrItem && a.Index != rmIndex {
		return a.Index, true
	}
	if a.Kind == AbbrTech && a.Index == 0 {
		return iuIndex, true
	}
	if a.Kind == AbbrTech && a.Index == 1 {
		return auIndex, true
	}
	return 0, false
}

// rmIndex is the item index of raw material units.
const rmIndex = 0

// ReadShipSpec reads a ship to build: its class, its name, and an optional
// amount to spend. It returns the reason the C engine refuses the class or
// name, or "".
// fhc: do_BUILD_command, from build_ship.
func ReadShipSpec(sc *Scanner) (ShipSpec, string) {
	var s ShipSpec
	s.Class = sc.ClassAbbr()
	if s.Class.Kind != AbbrShip || s.Class.Tonnage < 1 {
		return s, "Invalid ship class."
	}
	s.Name = sc.Name()
	if s.Name == "" {
		return s, "Invalid ship name."
	}
	s.Cost, s.HasCost = sc.Value()
	return s, ""
}

// parseBuild returns the parser for a build order.
// fhc: do_BUILD_command.
func parseBuild(v Verb) ParseFunc {
	return func(c Command) (Order, error) {
		o := BuildOrder{Kind: v}
		sc := c.Scanner()
		if o.Interspecies() {
			o.Fix = sc.Pos()
			o.Species = sc.NameRef()
			return o, nil
		}
		args, reason := ReadBuildArgs(sc, v == Continue)
		o.Args = args
		if reason != "" {
			return o, ignored(c, reason)
		}
		return o, nil
	}
}

// DevelopOrder is a DEVELOP order: build colonist units, mining units and
// manufacturing units for a colony, in the right mix for it.
//
//	DEVELOP [limit]
//	DEVELOP [limit] planet [, ship]
//
// Without a planet the order is for the producing planet. With a ship, the
// units are loaded onto it for the planet. A limit of 0 means the balance;
// without one, the order may also spend economic units.
type DevelopOrder struct {
	Limit    int
	HasLimit bool
	// More is set when a planet follows; it starts at Rest.
	More bool
	Rest int
}

// Verb returns Develop.
func (DevelopOrder) Verb() Verb { return Develop }

// LastValue returns the limit.
func (o DevelopOrder) LastValue() (int, bool) { return o.Limit, o.HasLimit }

// parseDevelop parses a DEVELOP order.
// fhc: do_DEVELOP_command, up to get_location.
func parseDevelop(c Command) (Order, error) {
	sc := c.Scanner()
	var o DevelopOrder
	o.Limit, o.HasLimit = sc.Value()
	if o.HasLimit && o.Limit < 0 {
		return o, ignored(c, "Invalid spending limit.")
	}
	o.Rest, o.More = sc.Pos(), sc.HasMore()
	return o, nil
}

// HasMore reports whether anything but spaces and tabs is left before the
// end of the line or a comment. A comma counts.
// fhc: the "more arguments" loops of do_DEVELOP_command.
func (s *Scanner) HasMore() bool {
	for i := s.pos; ; i++ {
		switch s.at(i) {
		case 0, ';', '\n':
			return false
		case ' ', '\t':
		default:
			return true
		}
	}
}

// EstimateOrder is an ESTIMATE order: estimate another species' tech
// levels.
//
//	ESTIMATE SP name
type EstimateOrder struct {
	Species NameRef
}

// Verb returns Estimate.
func (EstimateOrder) Verb() Verb { return Estimate }

// parseEstimate parses an ESTIMATE order.
// fhc: do_ESTIMATE_command.
func parseEstimate(c Command) (Order, error) {
	return EstimateOrder{Species: c.Scanner().NameRef()}, nil
}

// RecycleOrder is a RECYCLE order: turn items on the producing planet, or
// a ship at it, into economic units.
//
//	RECYCLE count item    or    RECYCLE ship
//
// A count of 0 means every unit the planet has. The ship's name must be
// spelled exactly.
type RecycleOrder struct {
	Items bool
	Count int
	Item  int
	Ship  NameRef
}

// Verb returns Recycle.
func (RecycleOrder) Verb() Verb { return Recycle }

// LastValue returns the count.
func (o RecycleOrder) LastValue() (int, bool) { return o.Count, o.Items }

// parseRecycle parses a RECYCLE order.
// fhc: do_RECYCLE_command.
func parseRecycle(c Command) (Order, error) {
	sc := c.Scanner()
	n, ok := sc.Value()
	if !ok {
		return RecycleOrder{Ship: sc.NameRef()}, nil
	}
	o := RecycleOrder{Items: true, Count: n}
	a := sc.ClassAbbr()
	if a.Kind != AbbrItem {
		return o, ignored(c, "Invalid item class in RECYCLE command.")
	}
	o.Item = a.Index
	if n < 0 {
		return o, ignored(c, "Invalid item count in RECYCLE command.")
	}
	return o, nil
}

// ResearchOrder is a RESEARCH order: spend on raising a tech level.
//
//	RESEARCH amount tech    or    RESEARCH tech amount
//
// An amount of 0 means the balance. The phase refuses a missing or
// negative amount, after it checks the tech level.
type ResearchOrder struct {
	Tech      int
	Amount    int
	HasAmount bool
	// Reversed is set when the amount follows the technology. The C
	// engine reads it only after checking the tech level.
	Reversed bool
}

// Verb returns Research.
func (ResearchOrder) Verb() Verb { return Research }

// LastValue returns the amount.
func (o ResearchOrder) LastValue() (int, bool) { return o.Amount, o.HasAmount }

// parseResearch parses a RESEARCH order.
// fhc: do_RESEARCH_command.
func parseResearch(c Command) (Order, error) {
	sc := c.Scanner()
	var o ResearchOrder
	o.Amount, o.HasAmount = sc.Value()
	a := sc.ClassAbbr()
	if a.Kind != AbbrTech {
		return o, ignored(c, "Invalid or missing technology.")
	}
	o.Tech = a.Index
	if !o.HasAmount {
		o.Amount, o.HasAmount = sc.Value()
		o.Reversed = true
	}
	return o, nil
}

// ShipyardOrder is a SHIPYARD order: add a shipyard to the producing
// planet. It takes no arguments.
type ShipyardOrder struct{}

// Verb returns Shipyard.
func (ShipyardOrder) Verb() Verb { return Shipyard }

// parseShipyard parses a SHIPYARD order.
// fhc: do_SHIPYARD_command.
func parseShipyard(Command) (Order, error) { return ShipyardOrder{}, nil }
