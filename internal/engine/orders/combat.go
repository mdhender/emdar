package orders

// The combat and strike sections' orders, and the production orders that set
// up combat (AMBUSH, INTERCEPT, HIDE).
//
// The parsers reject only what the C engine rejects on the text alone. The
// combat phase checks some things first, so its Rejected handler must test
// them before logging the parser's error, as fhc's combat order loop does:
//
//   - every combat command but BATTLE is "Missing BATTLE command!" when no
//     BATTLE order has been accepted yet;
//   - ENGAGE is "Too many ENGAGE orders!" when the battle already has the
//     maximum number of options.
//
// Some commands change the battle even when they are rejected: BATTLE clears
// the list of species to attack, HIJACK marks the species a hijacker, and
// WITHDRAW and HAVEN keep the values read before the bad one (see Set).

// BattleOrder is a BATTLE order: it opens the orders for a battle in a
// sector.
//
//	BATTLE x y z
type BattleOrder struct {
	X, Y, Z int
}

// Verb returns Battle.
func (BattleOrder) Verb() Verb { return Battle }

// parseBattle parses a BATTLE order.
// fhc: the BATTLE branch of combat's order loop.
func parseBattle(c Command) (Order, error) {
	sc := c.Scanner()
	var xyz [3]int
	for i := range xyz {
		v, ok := sc.Value()
		if !ok {
			return nil, ignored(c, "Invalid coordinates in command.")
		}
		xyz[i] = v
	}
	return BattleOrder{X: xyz[0], Y: xyz[1], Z: xyz[2]}, nil
}

// SummaryOrder is a SUMMARY order: report the battle in summary mode. It
// takes no arguments.
type SummaryOrder struct{}

// Verb returns Summary.
func (SummaryOrder) Verb() Verb { return Summary }

// parseSummary parses a SUMMARY order.
func parseSummary(Command) (Order, error) { return SummaryOrder{}, nil }

// WithdrawOrder is a WITHDRAW order: the conditions under which ships
// leave the battle.
//
//	WITHDRAW transport-age warship-age fleet-percentage
//
// Each value is 0 to 100.
type WithdrawOrder struct {
	TransportAge, WarshipAge, FleetPercentage int
	// Set is how many values, in order, were read and valid. It is less
	// than 3 only when the command is rejected; the C engine still applies
	// those values.
	Set int
}

// Verb returns Withdraw.
func (WithdrawOrder) Verb() Verb { return Withdraw }

// parseWithdraw parses a WITHDRAW order.
// fhc: the WITHDRAW branch of combat's order loop.
func parseWithdraw(c Command) (Order, error) {
	sc := c.Scanner()
	var o WithdrawOrder
	for _, p := range []*int{&o.TransportAge, &o.WarshipAge, &o.FleetPercentage} {
		v, ok := sc.Value()
		if !ok || v < 0 || v > 100 {
			return o, ignored(c, "Invalid argument in command.")
		}
		*p = v
		o.Set++
	}
	return o, nil
}

// HavenOrder is a HAVEN order: the sector that withdrawing ships go to.
//
//	HAVEN x y z
type HavenOrder struct {
	X, Y, Z int
	// Set is how many coordinates, in order, were read. It is less than 3
	// only when the command is rejected; the C engine still applies those
	// coordinates.
	Set int
}

// Verb returns Haven.
func (HavenOrder) Verb() Verb { return Haven }

// parseHaven parses a HAVEN order.
// fhc: the HAVEN branch of combat's order loop.
func parseHaven(c Command) (Order, error) {
	sc := c.Scanner()
	var o HavenOrder
	for _, p := range []*int{&o.X, &o.Y, &o.Z} {
		v, ok := sc.Value()
		if !ok {
			return o, ignored(c, "Invalid coordinates in command.")
		}
		*p = v
		o.Set++
	}
	return o, nil
}

// EngageOption is an ENGAGE option.
type EngageOption int

// The ENGAGE options, as the C engine numbers them.
const (
	DefenseInPlace EngageOption = iota
	DeepSpaceDefense
	PlanetDefense
	DeepSpaceFight
	PlanetAttack
	PlanetBombardment
	GermWarfare
	Siege
)

// NeedsPlanet reports whether the option names a planet.
func (o EngageOption) NeedsPlanet() bool {
	return o == PlanetDefense || (o >= PlanetAttack && o <= Siege)
}

// EngageOrder is an ENGAGE order: how the species fights the battle.
//
//	ENGAGE option          or    ENGAGE option planet
//
// The options that name a planet take its orbit number, 1 to 9. The strike
// section accepts only options 0 to 4.
type EngageOrder struct {
	Option EngageOption
	// Planet is the orbit number when Option.NeedsPlanet(), otherwise 0.
	Planet int
}

// Verb returns Engage.
func (EngageOrder) Verb() Verb { return Engage }

// parseEngage returns the ENGAGE parser for section s.
// fhc: the ENGAGE branch of combat's order loop.
func parseEngage(s Section) ParseFunc {
	return func(c Command) (Order, error) {
		sc := c.Scanner()
		v, ok := sc.Value()
		if !ok || v < int(DefenseInPlace) || v > int(Siege) {
			return nil, ignored(c, "Invalid ENGAGE option!")
		}
		o := EngageOrder{Option: EngageOption(v)}
		if s == SectionStrike && o.Option > PlanetAttack {
			return nil, ignored(c, "Invalid ENGAGE option for strike phase!")
		}
		if !o.Option.NeedsPlanet() {
			return o, nil
		}
		pn, ok := sc.Value()
		if !ok {
			return nil, ignored(c, "Missing planet argument in ENGAGE order!")
		}
		if pn < 1 || pn > 9 {
			return nil, ignored(c, "Invalid planet argument in ENGAGE order!")
		}
		o.Planet = pn
		return o, nil
	}
}

// HideShipOrder is a combat HIDE order: a landed ship tries to stay out of
// the battle.
//
//	HIDE ship
type HideShipOrder struct {
	// Ship names the ship. The class abbreviation is optional, so resolve
	// it with the species' ship names.
	Ship NameRef
}

// Verb returns Hide.
func (HideShipOrder) Verb() Verb { return Hide }

// parseHideShip parses a combat HIDE order. A planet abbreviation is never
// a ship.
// fhc: the HIDE branch of combat's order loop, and get_ship.
func parseHideShip(c Command) (Order, error) {
	r := c.Scanner().NameRef()
	if r.Abbr.Kind == AbbrPlanet {
		return nil, ignored(c, "Invalid or missing ship name!")
	}
	return HideShipOrder{Ship: r}, nil
}

// TargetOrder is a TARGET order: the strategic target, 1 to 4.
//
//	TARGET n
type TargetOrder struct {
	Target int
}

// Verb returns Target.
func (TargetOrder) Verb() Verb { return Target }

// parseTarget parses a TARGET order.
// fhc: the TARGET branch of combat's order loop.
func parseTarget(c Command) (Order, error) {
	v, ok := c.Scanner().Value()
	if !ok || v < 1 || v > 4 {
		return nil, ignored(c, "Invalid TARGET option!")
	}
	return TargetOrder{Target: v}, nil
}

// AttackOrder is an ATTACK or HIJACK order: a species to fight in the
// battle, or every declared enemy.
//
//	ATTACK SP name    or    ATTACK SP n    or    ATTACK 0
//
// The SP is optional. n is a species' distorted number, as other species'
// reports show it.
type AttackOrder struct {
	Kind Verb // Attack or Hijack
	// All is set for "ATTACK 0": every declared enemy.
	All bool
	// HasNumber is set when the target is written as a number; Number is
	// that number, which the phase matches against the distorted species
	// numbers. fhc tries every species number up to MAX_SPECIES, not only
	// the species in the game, so a number can name a species that does not
	// exist; the order is then logged but attacks no one.
	Number    int
	HasNumber bool
	// Name is the species name, read after the number if there is one. The
	// phase matches it, allowing spelling errors, when there is no number
	// or the number matches no species; it must be at least 5 bytes long.
	Name string
}

// Verb returns the order's verb.
func (o AttackOrder) Verb() Verb { return o.Kind }

// parseAttack returns the parser for an ATTACK or HIJACK order.
// fhc: the ATTACK/HIJACK branch of combat's order loop.
func parseAttack(v Verb) ParseFunc {
	return func(c Command) (Order, error) {
		sc := c.Scanner()
		o := AttackOrder{Kind: v}
		if n, ok := sc.Value(); ok && n == 0 {
			o.All = true
			return o, nil
		}
		// The SP may be left out. A word that is not SP is the name unless
		// a space or tab follows it, in which case the name is the next
		// word: fhc's quirk, kept for parity.
		start := sc.Pos()
		if sc.ClassAbbr().Kind != AbbrSpecies {
			if isdigit(sc.at(start)) || (sc.Peek() != ' ' && sc.Peek() != '\t') {
				sc.SetPos(start)
			}
		}
		if n, ok := sc.Value(); ok && !isalpha(sc.Peek()) {
			o.Number, o.HasNumber = n, true
		}
		o.Name = sc.Name()
		if !o.HasNumber && len(o.Name) < 5 {
			return nil, ignored(c, "Invalid species name!")
		}
		return o, nil
	}
}

// HideColonyOrder is a production HIDE order: the colony being produced
// for hides. It takes no arguments.
type HideColonyOrder struct{}

// Verb returns Hide.
func (HideColonyOrder) Verb() Verb { return Hide }

// parseHideColony parses a production HIDE order.
// fhc: do_HIDE_command.
func parseHideColony(Command) (Order, error) { return HideColonyOrder{}, nil }

// SpendOrder is an AMBUSH or INTERCEPT order: an amount the producing
// planet spends to prepare for combat.
//
//	AMBUSH amount    or    INTERCEPT amount
//
// An amount of 0 means the whole remaining balance.
type SpendOrder struct {
	Kind   Verb // Ambush or Intercept
	Amount int
}

// Verb returns the order's verb.
func (o SpendOrder) Verb() Verb { return o.Kind }

// LastValue returns the amount.
func (o SpendOrder) LastValue() (int, bool) { return o.Amount, true }

// parseSpend returns the parser for an AMBUSH or INTERCEPT order. The
// production phase checks for a preceding PRODUCTION order first.
// fhc: do_AMBUSH_command, do_INTERCEPT_command.
func parseSpend(v Verb) ParseFunc {
	return func(c Command) (Order, error) {
		n, ok := c.Scanner().Value()
		if !ok {
			return nil, ignored(c, "Invalid or missing amount.")
		}
		if n < 0 {
			return SpendOrder{Kind: v, Amount: n}, ignored(c, "Invalid or missing amount.")
		}
		return SpendOrder{Kind: v, Amount: n}, nil
	}
}
