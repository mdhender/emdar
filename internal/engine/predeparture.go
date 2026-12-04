package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/engine/rng"
	"github.com/mdhender/emdar/internal/model"
)

// The pre-departure phase: each species' START PRE-DEPARTURE orders, run in
// species order. Ships move between orbit, surface and deep space, cargo
// changes hands, starbases are built, planets are named or disbanded,
// colonists start installing units, and species change how they treat each
// other.
// fhc: preDepartureCommand and do_predeparture_orders in
// internal/game/predeparture.go, and the do_*_command routines they call.

// runPreDeparture runs the pre-departure phase.
func runPreDeparture(_ context.Context, st *PhaseState) error {
	p := &orderPhase{w: st.World, rand: st.Rand}
	g := orders.GrammarFor(orders.SectionPreDeparture)
	for _, sp := range speciesInOrder(p.w) {
		o := st.SectionOrders(sp.ID, g)
		if !o.Found {
			continue
		}
		p.begin(sp)
		p.str("\nPre-departure orders:\n")
		for _, e := range o.Entries {
			p.run(e)
		}
	}
	return nil
}

// orderPhase is the state of a phase that runs the orders of one section,
// species by species. Besides the species whose orders run, it holds two
// things the C engine keeps in globals from one order to the next, even
// across species: the last number an order read, and whether the next ship
// name must be spelled exactly.
type orderPhase struct {
	w    *model.World
	rand rng.Scoped
	sp   *model.Species
	log  logWrapper
	// postArrival would make TRANSFER need a populated destination planet.
	// Like the C engine's post_arrival_phase, nothing sets it, not even the
	// post-arrival phase.
	postArrival bool
	// value is the last number read, as get_value leaves it.
	value int
	// exactShip is set while the next ship name must be spelled exactly
	// (correct_spelling_required). A ship lookup that stops at a PL clears
	// it only at the next lookup that gets past that.
	exactShip bool
}

// begin starts logging the orders of sp.
func (p *orderPhase) begin(sp *model.Species) {
	p.sp = sp
	p.log = logWrapper{startOfLine: true, write: func(b []byte) { sp.Log = append(sp.Log, b...) }}
}

// str logs s through the line wrapper (log_string).
func (p *orderPhase) str(s string) { p.log.str(s) }

// direct writes s to the log past the line wrapper, as the C engine's
// fprintf to the log file does.
func (p *orderPhase) direct(s string) { p.sp.Log = append(p.sp.Log, s...) }

// ignore logs the refusal of an order for reason.
func (p *orderPhase) ignore(e orders.Entry, reason string) {
	p.direct(orders.IgnoredLog(e.Line, reason))
}

// warn logs a warning about an order that goes ahead changed.
func (p *orderPhase) warn(e orders.Entry, msg string) {
	p.direct("! WARNING: " + e.Line + "! " + msg + "\n")
}

// rnd returns a random number from 1 to max.
func (p *orderPhase) rnd(max int) int { return p.rand.Intn(max) + 1 }

// shipNameTruncated names a ship in the phase's log: class and name only.
func shipNameTruncated(sh *model.Ship) string { return shipName(sh, true, true) }

// run runs one order of the section.
func (p *orderPhase) run(e orders.Entry) {
	if vr, ok := e.Order.(orders.ValueReader); ok {
		if v, ok := vr.LastValue(); ok {
			p.value = v
		}
	}
	if e.Err != nil {
		p.direct(e.Err.(*orders.IgnoredError).Log())
		return
	}
	switch e.Verb {
	case orders.Ally:
		p.ally(e)
	case orders.Base:
		p.base(e)
	case orders.Deep:
		p.deep(e)
	case orders.Destroy:
		p.destroy(e)
	case orders.Disband:
		p.disband(e)
	case orders.Enemy, orders.Neutral:
		p.declare(e)
	case orders.Install:
		p.install(e)
	case orders.Land:
		p.land(e)
	case orders.Message:
		p.message(e)
	case orders.Name:
		p.name(e)
	case orders.Orbit:
		p.orbit(e)
	case orders.Repair:
		p.repair(e)
	case orders.Scan:
		p.scan(e)
	case orders.Send:
		p.send(e)
	case orders.Transfer:
		p.transfer(e)
	case orders.Unload:
		p.unload(e)
	case orders.Auto:
		p.auto()
	case orders.Teach:
		p.teach(e)
	case orders.Tech:
		// The C engine's call to do_TECH_command is commented out.
		p.ignore(e, orders.SectionPostArrival.InvalidReason())
	case orders.Telescope:
		p.telescope(e)
	case orders.Terraform:
		p.terraform(e)
	}
}

// getValue reads a number, keeping it as the last number read.
func (p *orderPhase) getValue(sc *orders.Scanner) (int, bool) {
	v, ok := sc.Value()
	if ok {
		p.value = v
	}
	return v, ok
}

// matchRef finds the entry that a name reference names, the way the C
// engine's get_ship, get_location and get_species_name do. It tries the
// name after the abbreviation and then, unless the abbreviation is of kind,
// the whole reference: first for an exact match, ignoring case, and then,
// unless exact is set, for a name of five or more letters that the
// reference matches better than any other, allowing small spelling errors.
// nameOf returns entry i's name, or false if the entry is not in use. It
// returns the entry, or -1, and the position after the reading it last
// tried. When exact is set it is cleared.
func matchRef(ref orders.NameRef, kind orders.AbbrKind, n int, nameOf func(int) (string, bool), exact *bool) (int, int) {
	type reading struct {
		name string
		end  int
	}
	r := [2]reading{{upperASCII(ref.Name), ref.NameEnd}, {upperASCII(ref.Name), ref.NameEnd}}
	if ref.Abbr.Kind != kind {
		r[1] = reading{upperASCII(ref.Bare), ref.BareEnd}
	}
	for _, rd := range r {
		for i := 0; i < n; i++ {
			if name, ok := nameOf(i); ok && upperASCII(name) == rd.name {
				if exact != nil {
					*exact = false
				}
				return i, rd.end
			}
		}
	}
	if exact != nil && *exact {
		*exact = false
		return -1, r[1].end
	}
	for _, rd := range r {
		best, bestScore, nextScore := -1, -9999, -9999
		for i := 0; i < n; i++ {
			name, ok := nameOf(i)
			if !ok {
				continue
			}
			if s := agrepScore(upperASCII(name), rd.name); s > bestScore {
				best, bestScore = i, s
			} else if s > nextScore {
				nextScore = s
			}
		}
		if best < 0 {
			// get_location scores its first planet, which is never
			// close enough; the others give up.
			if kind != orders.AbbrPlanet {
				return -1, rd.end
			}
			continue
		}
		name, _ := nameOf(best)
		if l := len(name); l >= 5 && closeEnough(bestScore, nextScore, l) {
			return best, rd.end
		}
	}
	return -1, r[1].end
}

// findShipRef returns the species' ship that ref names, and the position
// after the name. A planet reference is never a ship; the position is then
// start.
// fhc: get_ship.
func (p *orderPhase) findShipRef(ref orders.NameRef, start int) (*model.Ship, int) {
	return p.findShipIn(p.sp.Ships, ref, start)
}

// findShipIn is findShipRef over ships, which may be another species'.
func (p *orderPhase) findShipIn(ships []*model.Ship, ref orders.NameRef, start int) (*model.Ship, int) {
	if ref.Abbr.Kind == orders.AbbrPlanet {
		return nil, start
	}
	i, end := matchRef(ref, orders.AbbrShip, len(ships), func(i int) (string, bool) {
		return ships[i].Name, ships[i].PN != 99
	}, &p.exactShip)
	if i < 0 {
		return nil, end
	}
	return ships[i], end
}

// getShip reads a ship's name and returns the ship, or nil.
func (p *orderPhase) getShip(sc *orders.Scanner) *model.Ship {
	start := sc.Pos()
	sh, end := p.findShipRef(sc.NameRef(), start)
	sc.SetPos(end)
	return sh
}

// shipOrderShip returns the ship a DEEP, LAND, ORBIT or REPAIR order names,
// and a scanner just after its name. When the ship is not found, the order
// is read again after FixSeparator, as the C engine does for a missing
// comma or tab.
func (p *orderPhase) shipOrderShip(e orders.Entry, ref orders.NameRef, fix int) (*model.Ship, *orders.Scanner) {
	sc := e.Scanner()
	sh, end := p.findShipRef(ref, fix)
	if sh != nil {
		sc.SetPos(end)
		return sh, sc
	}
	sc.SetPos(fix)
	sc.FixSeparator()
	return p.getShip(sc), sc
}

// place is where a location reference resolves: coordinates, and the named
// planet if it names one.
type place struct {
	x, y, z, pn int
	nampla      *model.Nampla
	system      *model.System
}

// resolveLocation resolves a location reference that ends, for a named
// planet, at the end of the reading that matches. It reports false for
// coordinates with no star or no such planet, or a name that matches none
// of the species' named planets.
// fhc: get_location.
func (p *orderPhase) resolveLocation(l orders.LocationRef) (place, int, bool) {
	if l.Coords {
		pl := place{x: l.X, y: l.Y, z: l.Z, pn: l.PN}
		if l.N < 3 {
			return pl, 0, false
		}
		if pl.pn == 0 {
			return pl, 0, true
		}
		for _, s := range p.w.Systems {
			if s.X == pl.x && s.Y == pl.y && s.Z == pl.z {
				pl.system = s
				return pl, 0, pl.pn <= len(s.Planets)
			}
		}
		return pl, 0, false
	}
	namplas := p.sp.Namplas
	i, end := matchRef(l.Name, orders.AbbrPlanet, len(namplas), func(i int) (string, bool) {
		return namplas[i].Name, namplas[i].PN != 99
	}, nil)
	if i < 0 {
		return place{}, end, false
	}
	np := namplas[i]
	return place{x: np.X, y: np.Y, z: np.Z, pn: np.PN, nampla: np}, end, true
}

// getLocation reads a location and resolves it, leaving the scanner after
// it.
func (p *orderPhase) getLocation(sc *orders.Scanner) (place, bool) {
	l := sc.Location()
	if v, ok := l.LastValue(); ok {
		p.value = v
	}
	pl, end, ok := p.resolveLocation(l)
	if !l.Coords {
		sc.SetPos(end)
	}
	return pl, ok
}

// location resolves an order's location reference.
func (p *orderPhase) location(l orders.LocationRef) (place, bool) {
	pl, _, ok := p.resolveLocation(l)
	return pl, ok
}

// transferPoint is a ship or a named planet that items move from or to.
type transferPoint struct {
	ship   *model.Ship
	nampla *model.Nampla
}

// getTransferPoint reads a ship or a named planet: an exactly spelled ship
// name first, then a planet, then a ship name with spelling errors.
// fhc: get_transfer_point.
func (p *orderPhase) getTransferPoint(sc *orders.Scanner) (transferPoint, bool) {
	start := sc.Pos()
	p.exactShip = true
	if sh := p.getShip(sc); sh != nil {
		return transferPoint{ship: sh}, true
	}
	sc.SetPos(start)
	if pl, ok := p.getLocation(sc); ok {
		return transferPoint{nampla: pl.nampla}, pl.nampla != nil
	}
	sc.SetPos(start)
	if sh := p.getShip(sc); sh != nil {
		return transferPoint{ship: sh}, true
	}
	return transferPoint{}, false
}

// findSpecies returns the species that ref names, or nil.
// fhc: get_species_name.
func (p *orderPhase) findSpecies(ref orders.NameRef) *model.Species {
	sp, _ := p.findSpeciesRef(ref)
	return sp
}

// findSpeciesRef is findSpecies that also returns the position after the
// reading of the name it last tried.
func (p *orderPhase) findSpeciesRef(ref orders.NameRef) (*model.Species, int) {
	var list []*model.Species
	for n := 1; n <= p.w.Galaxy.NumSpecies; n++ {
		if sp := p.w.SpeciesByNumber(n); sp != nil {
			list = append(list, sp)
		}
	}
	i, end := matchRef(ref, orders.AbbrSpecies, len(list), func(i int) (string, bool) {
		return list[i].Name, true
	}, nil)
	if i < 0 {
		return nil, end
	}
	return list[i], end
}

// contactMask returns the word and bit of a species in a contact bitfield.
func contactMask(speciesNumber int) (int, uint32) {
	return (speciesNumber - 1) / 32, uint32(1) << uint((speciesNumber-1)%32)
}

// ally runs an ALLY order.
// fhc: do_ALLY_command.
func (p *orderPhase) ally(e orders.Entry) {
	other := p.findSpecies(e.Order.(orders.Declaration).Species)
	if other == nil {
		p.ignore(e, "Invalid or missing argument in ALLY command.")
		return
	}
	w, bit := contactMask(other.ID)
	if p.sp.Contact[w]&bit == 0 {
		p.ignore(e, "You can't declare alliance with a species you haven't met.")
		return
	}
	p.sp.Ally[w] |= bit
	p.sp.Enemy[w] &^= bit
	p.str("    Alliance was declared with SP " + other.Name + ".\n")
}

// declare runs an ENEMY or NEUTRAL order.
// fhc: do_ENEMY_command, do_NEUTRAL_command.
func (p *orderPhase) declare(e orders.Entry) {
	d := e.Order.(orders.Declaration)
	what, word := "Enmity", "ENEMY"
	if d.Kind == orders.Neutral {
		what, word = "Neutrality", "NEUTRAL"
	}
	target := "ALL species"
	if d.All {
		for i := range p.sp.Enemy {
			p.sp.Ally[i] = 0
			if d.Kind == orders.Enemy {
				p.sp.Enemy[i] = ^uint32(0)
			} else {
				p.sp.Enemy[i] = 0
			}
		}
	} else {
		other := p.findSpecies(d.Species)
		if other == nil {
			p.ignore(e, "Invalid or missing argument in "+word+" command.")
			return
		}
		w, bit := contactMask(other.ID)
		if d.Kind == orders.Enemy {
			p.sp.Enemy[w] |= bit
		} else {
			p.sp.Enemy[w] &^= bit
		}
		p.sp.Ally[w] &^= bit
		target = "SP " + other.Name
	}
	p.str("    " + what + " was declared towards " + target + ".\n")
}

// message runs a MESSAGE order: it stores the text under a new random
// message number for the finish phase to deliver.
// fhc: do_MESSAGE_command.
func (p *orderPhase) message(e orders.Entry) {
	o := e.Order.(orders.MessageOrder)
	to := p.findSpecies(o.To)
	if to == nil {
		p.ignore(e, "Invalid species name in MESSAGE command.")
		return
	}
	number := 0
	for {
		number = 100000 + p.rnd(32000)
		if _, used := p.w.Messages[number]; !used {
			break
		}
	}
	if p.w.Messages == nil {
		p.w.Messages = map[int]string{}
	}
	p.w.Messages[number] = strings.Join(o.Body, "")
	p.str("    A message was sent to SP " + to.Name + ".\n")
	if o.Unterminated {
		p.str("  ! WARNING: Message was not properly terminated with ZZZ!" +
			" Any orders that follow the message will be assumed" +
			" to be part of the message and will be ignored!\n")
	}
	p.w.Transactions = append(p.w.Transactions, model.Transaction{
		Type: model.MessageToSpecies, Value: number,
		Number1: p.sp.ID, Name1: p.sp.Name, Number2: to.ID, Name2: to.Name,
	})
}

// send runs a SEND order.
// fhc: do_SEND_command.
func (p *orderPhase) send(e orders.Entry) {
	o := e.Order.(orders.SendOrder)
	available := p.sp.EconUnits
	count := o.Count
	if count == 0 {
		count = available
	}
	if count == 0 {
		p.ignore(e, "You do not have any EUs available!")
		return
	}
	if available < count {
		if available == 0 {
			p.ignore(e, "You do not have any EUs!")
			return
		}
		p.warn(e, fmt.Sprintf("You do not have %d EUs! Substituting %d for %d.", count, available, count))
		count = available
	}
	to := p.findSpecies(o.To)
	if to == nil {
		p.ignore(e, "Invalid species name in SEND command.")
		return
	}
	p.direct(fmt.Sprintf("!!! Order: SEND %d/%d SP%02d %s\n", available, p.sp.EconUnits, to.ID, to.Name))
	w, bit := contactMask(to.ID)
	if p.sp.Contact[w]&bit == 0 {
		p.ignore(e, "You can't SEND to a species you haven't met.")
		return
	}
	if p.sp.Enemy[w]&bit != 0 {
		p.ignore(e, "You may not SEND economic units to an ENEMY.")
		return
	}
	units := " economic unit was"
	if count > 1 {
		units = " economic units were"
	}
	p.str(fmt.Sprintf("    %d%s sent to SP %s.\n", count, units, to.Name))
	p.sp.EconUnits -= count
	p.w.Transactions = append(p.w.Transactions, model.Transaction{
		Type: model.EUTransfer, Donor: p.sp.ID, Recipient: to.ID, Value: count,
		Name1: p.sp.Name, Name2: to.Name,
	})
	to.EconUnits += count
}

// inTransit refuses an order for a ship that is under construction or
// that jumped during combat. underConstruction is the message for the
// first.
func (p *orderPhase) inTransit(e orders.Entry, sh *model.Ship, underConstruction string) bool {
	switch sh.Status {
	case model.UnderConstruction:
		p.ignore(e, underConstruction)
	case model.ForcedJump, model.JumpedInCombat:
		p.ignore(e, "Ship jumped during combat and is still in transit.")
	default:
		return false
	}
	return true
}

// deep runs a DEEP order.
// fhc: do_DEEP_command.
func (p *orderPhase) deep(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, _ := p.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Invalid ship name in ORBIT command.")
		return
	}
	if sh.ShipType == model.Starbase {
		p.ignore(e, "DEEP order may not be given for a starbase.")
		return
	}
	if p.inTransit(e, sh, "Ship is still under construction.") {
		return
	}
	if disbandedShip(p.sp, sh) {
		p.ignore(e, "This ship is salvage of a disbanded colony!")
		return
	}
	sh.PN = 0
	sh.Status = model.InDeepSpace
	p.str("    " + shipNameTruncated(sh) + " moved into deep space.\n")
}

// destroy runs a DESTROY order. The ship's name must be spelled exactly.
// fhc: do_DESTROY_command.
func (p *orderPhase) destroy(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	p.exactShip = true
	sh, _ := p.findShipRef(o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Invalid ship or starbase name in DESTROY command.")
		return
	}
	p.str("    " + shipNameTruncated(sh) + " was destroyed.\n")
	deleteShip(sh)
}

// disband runs a DISBAND order.
// fhc: do_DISBAND_command.
func (p *orderPhase) disband(e orders.Entry) {
	pl, ok := p.location(e.Order.(orders.DisbandOrder).Planet)
	np := pl.nampla
	if !ok || np == nil {
		p.ignore(e, "Invalid planet name in DISBAND command.")
		return
	}
	if np.Status&model.HomePlanet != 0 {
		p.ignore(e, "You cannot disband your home planet!")
		return
	}
	if np.SiegeEff != 0 {
		p.ignore(e, "You cannot disband a planet that is under siege!")
		return
	}
	np.Status |= model.DisbandedColony
	np.ItemQuantity[model.CU] += np.MiBase + np.MaBase
	np.ItemQuantity[model.IU] += np.MiBase / 2
	np.ItemQuantity[model.AU] += np.MaBase / 2
	np.MiBase, np.MaBase = 0, 0
	p.str("    The colony on PL " + np.Name + " was ordered to disband.\n")
}

// alienHome reports whether np is the populated home planet of another
// species.
func (p *orderPhase) alienHome(np *model.Nampla) bool {
	for n := 1; n <= p.w.Galaxy.NumSpecies; n++ {
		alien := p.w.SpeciesByNumber(n)
		if n == p.sp.ID || alien == nil {
			continue
		}
		home := alien.Namplas[0]
		if home.X == np.X && home.Y == np.Y && home.Z == np.Z && home.PN == np.PN && home.Status&model.Populated != 0 {
			return true
		}
	}
	return false
}

// rebuildAllowance returns how much of a bombed home planet's original
// base may be installed again, or false for a healthy home planet. A
// colony has no limit.
func (p *orderPhase) rebuildAllowance(np *model.Nampla) (reb int, recovering, ok bool) {
	if np.Status&model.HomePlanet == 0 {
		return 0, false, true
	}
	reb = p.sp.HpOriginalBase - (np.MiBase + np.MaBase + np.IUsToInstall + np.AUsToInstall)
	return reb, reb > 0, reb > 0
}

// install runs an INSTALL order.
// fhc: do_INSTALL_command.
func (p *orderPhase) install(e orders.Entry) {
	o := e.Order.(orders.InstallOrder)
	pl, ok := p.location(o.Planet)
	np := pl.nampla
	if !ok || np == nil {
		p.ignore(e, "Invalid planet name in INSTALL command.")
		return
	}
	if p.alienHome(np) {
		p.ignore(e, "You may not colonize someone else's populated home planet!")
		return
	}
	reb, recovering, ok := p.rebuildAllowance(np)
	if !ok {
		p.ignore(e, "Installation not allowed on a healthy home planet!")
		return
	}
	all, count, item := o.All, o.Count, o.Item
	for {
		if count == 0 {
			count = min(np.ItemQuantity[item], np.ItemQuantity[model.CU])
			if count == 0 {
				if all {
					count, item, all = 0, model.AU, false
					continue
				}
				return
			}
		} else if np.ItemQuantity[item] < count {
			p.warn(e, fmt.Sprintf("Planet does not have %d %ss. Substituting 0 for %d!", count, model.ItemAbbr[item], count))
			count = 0
			continue
		}
		if recovering {
			count = min(count, reb)
			reb -= count
		}
		if available := np.ItemQuantity[model.CU]; available < count {
			if available <= 0 {
				p.ignore(e, "No colonist units on planet for installation.")
				return
			}
			p.warn(e, fmt.Sprintf("Planet does not have %d CUs. Substituting %d for %d!", count, available, count))
			count = available
		}
		np.ItemQuantity[model.CU] -= count
		np.ItemQuantity[item] -= count
		if item == model.IU {
			np.IUsToInstall += count
		} else {
			np.AUsToInstall += count
		}
		p.str(fmt.Sprintf("    Installation of %d %s%s began on PL %s.\n", count, model.ItemName[item], plural(count), np.Name))
		if !all {
			break
		}
		count, item, all = 0, model.AU, false
	}
	checkPopulation(np)
}

// plural returns "s" unless n is 1.
func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// land runs a LAND order. A ship may land on the species' own colony, or
// with permission on an allied species' colony.
// fhc: do_LAND_command.
func (p *orderPhase) land(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, sc := p.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Invalid ship name in LAND command.")
		return
	}
	if sh.ShipType == model.Starbase {
		p.ignore(e, "A starbase cannot land on a planet!")
		return
	}
	if p.inTransit(e, sh, "Ship is still under construction.") {
		return
	}

	pn, found := p.getValue(sc)
	var np *model.Nampla
	var requested, alienHere, landed bool
	for {
		requested, alienHere, landed = false, false, false
		if !found {
			pl, ok := p.getLocation(sc)
			np = pl.nampla
			found = ok && np != nil
		} else {
			// The species' own colony, or one of an allied species, at
			// the planet number.
			found, requested = false, true
			w, bit := contactMask(p.sp.ID)
		search:
			for n := 1; n <= p.w.Galaxy.NumSpecies; n++ {
				alien := p.w.SpeciesByNumber(n)
				if alien == nil {
					continue
				}
				for _, anp := range alien.Namplas {
					if anp.X != sh.X || anp.Y != sh.Y || anp.Z != sh.Z || anp.PN != pn || anp.Status&model.Populated == 0 {
						continue
					}
					if alien == p.sp {
						np, found, alienHere, requested = anp, true, false, false
						break search
					}
					alienHere = true
					if alien.Ally[w]&bit == 0 {
						continue
					}
					found = true
					break
				}
				if found {
					break
				}
			}
		}

		if requested && alienHere {
			landed = found
			p.notifyLanding(sh, pn, landed, &np)
			found = true
		}
		if alienHere && !landed {
			return
		}
		if !found {
			if (sh.Status == model.InOrbit || sh.Status == model.OnSurface) && !requested {
				// The planet was left out: land where the ship is.
				pn, found = sh.PN, true
				p.value = pn
				continue
			}
			p.ignore(e, "Invalid or missing planet in LAND command.")
			return
		}
		break
	}

	if sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z {
		p.ignore(e, "Ship and planet are not in the same sector.")
		return
	}
	if np.Status&model.Populated == 0 {
		p.ignore(e, "Planet in LAND command is not populated.")
		return
	}
	sh.PN = np.PN
	sh.Status = model.OnSurface
	if requested && alienHere {
		return // Already logged.
	}

	p.str("    " + shipNameTruncated(sh))
	if np.SiegeEff == 0 {
		p.str(" landed on PL " + np.Name + ".\n")
		return
	}
	// The besiegers may detect the landing.
	siege := max(np.SiegeEff, -np.SiegeEff)
	detected := false
	if p.rnd(100) <= siege {
		detected = true
		for _, t := range p.w.Transactions {
			if t.Type != model.BesiegePlanet || t.X != np.X || t.Y != np.Y || t.Z != np.Z || t.PN != np.PN || t.Number2 != p.sp.ID {
				continue
			}
			p.w.Transactions = append(p.w.Transactions, model.Transaction{
				Type: model.DetectionDuringSiege, Value: 1,
				Name1: np.Name, Name2: shipNameTruncated(sh), Name3: p.sp.Name, Number3: t.Number1,
			})
		}
	}
	switch {
	case p.rnd(100) <= siege:
		// The ship does not know whether it was detected.
		p.str(" may have been detected by the besiegers when it landed on PL " + np.Name)
	case detected:
		p.str(" was detected by the besiegers when it landed on PL " + np.Name)
	default:
		p.str(" landed on PL " + np.Name + " without being detected by the besiegers")
	}
	p.str(".\n")
}

// notifyLanding logs, for each other species with a populated colony at
// planet pn of the ship's sector, whether the ship was granted or denied
// permission to land there, and records the request for that species. A
// ship that landed is logged only for the allies that let it. np is set to
// the last colony logged.
func (p *orderPhase) notifyLanding(sh *model.Ship, pn int, landed bool, np **model.Nampla) {
	w, bit := contactMask(p.sp.ID)
	for n := 1; n <= p.w.Galaxy.NumSpecies; n++ {
		alien := p.w.SpeciesByNumber(n)
		if alien == nil || alien == p.sp {
			continue
		}
		for _, anp := range alien.Namplas {
			if anp.X != sh.X || anp.Y != sh.Y || anp.Z != sh.Z || anp.PN != pn || anp.Status&model.Populated == 0 {
				continue
			}
			allied := alien.Ally[w]&bit != 0
			if landed && !allied {
				continue
			}
			if landed {
				p.str("    " + shipNameTruncated(sh) + " was granted")
			} else {
				p.str("!!! " + shipNameTruncated(sh) + " was denied")
			}
			p.str(" permission to land on PL " + anp.Name + " by SP " + alien.Name + ".\n")
			*np = anp
			value := 0
			if landed {
				value = 1
			}
			p.w.Transactions = append(p.w.Transactions, model.Transaction{
				Type: model.LandingRequest, Value: value, Number1: alien.ID,
				Name1: anp.Name, Name2: shipNameTruncated(sh), Name3: p.sp.Name,
			})
			break
		}
	}
}

// name runs a NAME order.
// fhc: do_NAME_command.
func (p *orderPhase) name(e orders.Entry) {
	o := e.Order.(orders.NameOrder)
	pl, ok := p.location(o.Location)
	if !ok {
		p.ignore(e, "Invalid coordinates in NAME command.")
		return
	}
	if o.Name == "" {
		p.ignore(e, "Invalid planet name in NAME command.")
		return
	}
	var unused *model.Nampla
	upper := upperASCII(o.Name)
	for _, np := range p.sp.Namplas {
		if np.PN == 99 {
			unused = np
			continue
		}
		if np.X == pl.x && np.Y == pl.y && np.Z == pl.z && np.PN == pl.pn {
			p.ignore(e, "The planet at these coordinates already has a name.")
			return
		}
		if upperASCII(np.Name) == upper {
			p.ignore(e, "Planet in NAME command already exists.")
			return
		}
	}
	np := unused
	if np == nil {
		np = &model.Nampla{Name: "Unused", PN: 99}
		p.sp.Namplas = append(p.sp.Namplas, np)
		p.sp.NumNamplas++
	}
	planet := pl.system.Planets[pl.pn-1]
	np.Name, np.X, np.Y, np.Z, np.PN = o.Name, pl.x, pl.y, pl.z, pl.pn
	np.Status = model.Colony
	np.Planet = planet
	np.Message = planet.Message
	w, bit := contactMask(p.sp.ID)
	pl.system.VisitedBy[w] |= bit
	p.str(fmt.Sprintf("    Named PL %s at %d %d %d, planet #%d.\n", np.Name, np.X, np.Y, np.Z, np.PN))
}

// orbit runs an ORBIT order.
// fhc: do_ORBIT_command.
func (p *orderPhase) orbit(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, sc := p.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Invalid ship name in ORBIT command.")
		return
	}
	if p.inTransit(e, sh, "Ship is still under construction.") {
		return
	}
	if sh.JustJumped == 50 {
		p.ignore(e, "ORBIT not allowed immediately after a MOVE!")
		return
	}
	if disbandedShip(p.sp, sh) {
		p.ignore(e, "This ship is salvage of a disbanded colony!")
		return
	}

	pn, numbered := p.getValue(sc)
	var np *model.Nampla
	for !numbered {
		pl, ok := p.getLocation(sc)
		np = pl.nampla
		if ok && np != nil {
			break
		}
		if sh.Status == model.InOrbit || sh.Status == model.OnSurface {
			// The planet was left out: orbit where the ship is.
			pn, numbered = sh.PN, true
			p.value = pn
			break
		}
		p.ignore(e, "Invalid or missing planet in ORBIT command.")
		return
	}
	if numbered {
		valid := false
		for _, s := range p.w.Systems {
			if s.X == sh.X && s.Y == sh.Y && s.Z == sh.Z {
				valid = pn >= 1 && pn <= len(s.Planets)
				break
			}
		}
		if !valid {
			p.ignore(e, "Invalid planet in ORBIT command.")
			return
		}
		sh.PN = pn
	} else {
		if sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z {
			p.ignore(e, "Ship and planet are not in the same sector.")
			return
		}
		sh.PN = np.PN
	}
	sh.Status = model.InOrbit

	// Name a numbered planet if the species has named it.
	if numbered {
		for _, n := range p.sp.Namplas {
			if n.X == sh.X && n.Y == sh.Y && n.Z == sh.Z && n.PN == pn {
				np, numbered = n, false
				break
			}
		}
	}
	where := ""
	if numbered {
		where = fmt.Sprintf("planet number %d", pn)
	} else {
		where = "PL " + np.Name
	}
	p.str("    " + shipNameTruncated(sh) + " entered orbit around " + where + ".\n")
}

// repair runs a REPAIR order.
// fhc: do_REPAIR_command.
func (p *orderPhase) repair(e orders.Entry) {
	o := e.Order.(orders.RepairOrder)
	if o.Pool {
		p.poolRepair(o.X, o.Y, o.Z, o.Age)
		return
	}
	sh, sc := p.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Ship to be repaired does not exist.")
		return
	}
	if sh.Status == model.UnderConstruction {
		p.ignore(e, "Item to be repaired is still under construction.")
		return
	}
	if sh.Age < 1 {
		p.ignore(e, "Ship or starbase is too new to repair.")
		return
	}
	var units, reduction int
	if n, ok := p.getValue(sc); ok {
		units = n
		if n == 0 {
			units = sh.ItemQuantity[model.DR]
		}
		reduction = 16 * units / sh.Tonnage
		if reduction > sh.Age {
			reduction = sh.Age
			units = (reduction*sh.Tonnage + 15) / 16
		}
	} else {
		reduction = sh.Age
		units = (reduction*sh.Tonnage + 15) / 16
	}
	if units > sh.ItemQuantity[model.DR] {
		if sh.ItemQuantity[model.DR] == 0 {
			p.ignore(e, "Ship does not have any DRs!")
			return
		}
		p.warn(e, fmt.Sprintf("Ship does not have %d DRs. Substituting %d for %d.", units, sh.ItemQuantity[model.DR], units))
		units = sh.ItemQuantity[model.DR]
	}
	reduction = 16 * units / sh.Tonnage
	if reduction < 1 {
		// The C engine tests the last number read, which may belong to an
		// earlier order.
		if p.value == 0 {
			return
		}
		p.ignore(e, fmt.Sprintf("%d DRs is not enough to do a repair.", units))
		return
	}
	before := sh.Age
	sh.Age = max(sh.Age-reduction, 0)
	sh.ItemQuantity[model.DR] -= units
	p.logRepair(sh, units, before)
}

// logRepair logs the repair of a ship.
func (p *orderPhase) logRepair(sh *model.Ship, units, before int) {
	p.str(fmt.Sprintf("    %s was repaired using %d %s%s. Age went from %d to %d.\n",
		shipNameTruncated(sh), units, model.ItemName[model.DR], plural(units), before, sh.Age))
}

// poolRepair pools the damage repair units of the species' ships in a
// sector and repairs the most damaged ships first, down to age.
func (p *orderPhase) poolRepair(x, y, z, age int) {
	at := func(sh *model.Ship) bool { return sh.PN != 99 && sh.X == x && sh.Y == y && sh.Z == z }
	total := 0
	for _, sh := range p.sp.Ships {
		if at(sh) {
			total += sh.ItemQuantity[model.DR]
			sh.Special = 0
		}
	}
	used := 0
	for total > 0 {
		var damaged *model.Ship
		maxAge := 0
		for _, sh := range p.sp.Ships {
			if at(sh) && sh.Special == 0 && sh.Status != model.UnderConstruction && sh.Age > maxAge {
				maxAge, damaged = sh.Age, sh
			}
		}
		if maxAge == 0 {
			break
		}
		damaged.Special = 99
		reduction := maxAge - age
		units := (reduction*damaged.Tonnage + 15) / 16
		if units > total {
			units = total
			reduction = 16 * units / damaged.Tonnage
		}
		if reduction < 1 {
			continue // The ship is too big.
		}
		before := damaged.Age
		damaged.Age = max(damaged.Age-reduction, 0)
		p.logRepair(damaged, units, before)
		total -= units
		used += units
	}
	for _, sh := range p.sp.Ships {
		if used == 0 {
			break
		}
		if !at(sh) || sh.ItemQuantity[model.DR] < 1 {
			continue
		}
		n := min(sh.ItemQuantity[model.DR], used)
		sh.ItemQuantity[model.DR] -= n
		used -= n
	}
}

// scan runs a SCAN order: the ship's sector is written to the log.
// fhc: do_SCAN_command.
func (p *orderPhase) scan(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, _ := p.findShipRef(o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Invalid ship name in SCAN command.")
		return
	}
	if p.inTransit(e, sh, "Ship is still under construction.") {
		return
	}
	var star *model.System
	for _, s := range p.w.Systems {
		if s.X == sh.X && s.Y == sh.Y && s.Z == sh.Z {
			star = s
			s.RecordScan(p.sp.ID, p.w.Galaxy.TurnNumber+1)
			break
		}
	}
	p.direct("\nScan done by " + shipNameTruncated(sh) + ":\n\n")
	if star == nil {
		p.direct(fmt.Sprintf("Scan Report: There is no star system at x = %d, y = %d, z = %d.\n", sh.X, sh.Y, sh.Z))
	} else {
		ev := recordSystemScan(p.w, p.sp.ID, p.w.Galaxy.TurnNumber+1, star)
		p.direct(scanReportFromEvent(star, p.sp, ev))
	}
	p.direct("\n")
}

// snapshotSystemScan captures a star system's scan-observable attributes into
// a SystemScan event without mutating the world.
func snapshotSystemScan(speciesID, turn, seq int, star *model.System) model.SystemScan {
	ev := model.SystemScan{
		SpeciesID:  speciesID,
		X:          star.X,
		Y:          star.Y,
		Z:          star.Z,
		Turn:       turn,
		Seq:        seq,
		NumPlanets: len(star.Planets),
		WormHere:   star.WormHere,
		Planets:    make([]model.PlanetScan, len(star.Planets)),
	}
	for i, pl := range star.Planets {
		orbit := pl.Orbit
		if orbit == 0 {
			orbit = i + 1
		}
		ev.Planets[i] = model.PlanetScan{
			Orbit:            orbit,
			Diameter:         pl.Diameter,
			Gravity:          pl.Gravity,
			TemperatureClass: pl.TemperatureClass,
			PressureClass:    pl.PressureClass,
			MiningDifficulty: pl.MiningDifficulty,
			Gas:              pl.Gas,
			GasPercent:       pl.GasPercent,
		}
	}
	return ev
}

// recordSystemScan captures a scan observation of star for speciesID on turn
// and appends it to w.SystemScans.
func recordSystemScan(w *model.World, speciesID, turn int, star *model.System) model.SystemScan {
	ev := snapshotSystemScan(speciesID, turn, len(w.SystemScans), star)
	w.SystemScans = append(w.SystemScans, ev)
	return ev
}

// The star type, color and size letters of a scan report.
const (
	starTypeChars  = " dD g"
	starColorChars = " OBAFGKM"
	starSizeChars  = "0123456789"
)

// scanReport returns the scan of a sector: its star and planets, with the
// life support level the species needs on each planet.
// fhc: scan.
func scanReport(w *model.World, sp *model.Species, x, y, z int) string {
	var star *model.System
	for _, s := range w.Systems {
		if s.X == x && s.Y == y && s.Z == z {
			star = s
			break
		}
	}
	if star == nil {
		return fmt.Sprintf("Scan Report: There is no star system at x = %d, y = %d, z = %d.\n", x, y, z)
	}
	ev := snapshotSystemScan(sp.ID, w.Galaxy.TurnNumber, 0, star)
	return scanReportFromEvent(star, sp, ev)
}

// scanReportFromEvent formats a scan report directly from an emitted
// SystemScan observation so the event log and stored observation cannot
// disagree.
func scanReportFromEvent(star *model.System, sp *model.Species, ev model.SystemScan) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Coordinates:\tx = %d\ty = %d\tz = %d", ev.X, ev.Y, ev.Z)
	fmt.Fprintf(&b, "\tstellar type = %c%c%c", starTypeChars[star.Type], starColorChars[star.Color], starSizeChars[star.Size])
	fmt.Fprintf(&b, "   %d planets.\n\n", ev.NumPlanets)
	if ev.WormHere {
		b.WriteString("This star system is the terminus of a natural wormhole.\n\n")
	}
	b.WriteString("               Temp  Press Mining\n")
	b.WriteString("  #  Dia  Grav Class Class  Diff  LSN  Atmosphere\n")
	b.WriteString(" ---------------------------------------------------------------------\n")
	if ev.NumPlanets == 0 {
		b.WriteString("\n\tThis star is a nova remnant. Any planets it may have once\n")
		b.WriteString("\thad have been blown away.\n\n")
		return b.String()
	}
	home := sp.HomePlanet()
	for i, pl := range ev.Planets {
		fmt.Fprintf(&b, "  %d  %3d  %d.%02d  %2d    %2d    %d.%02d %4d  ",
			i+1, pl.Diameter, pl.Gravity/100, pl.Gravity%100, pl.TemperatureClass, pl.PressureClass,
			pl.MiningDifficulty/100, pl.MiningDifficulty%100, lifeSupportNeeded(sp, home, pl.Planet()))
		gases := 0
		for n := 0; n < 4; n++ {
			if pl.GasPercent[n] > 0 {
				if gases > 0 {
					b.WriteString(",")
				}
				fmt.Fprintf(&b, "%s(%d%%)", model.GasString[pl.Gas[n]], pl.GasPercent[n])
				gases++
			}
		}
		if gases == 0 {
			b.WriteString("No atmosphere")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// unload runs an UNLOAD order: the ship's colonists and units go to the
// named planet it is at, and the colonists start installing the units.
// fhc: do_UNLOAD_command.
func (p *orderPhase) unload(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, _ := p.findShipRef(o.Ship, o.Fix)
	if sh == nil {
		p.ignore(e, "Invalid ship name in UNLOAD command.")
		return
	}
	if p.inTransit(e, sh, "Ship is still under construction.") {
		return
	}
	var np *model.Nampla
	for _, n := range p.sp.Namplas {
		if n.X == sh.X && n.Y == sh.Y && n.Z == sh.Z && n.PN == sh.PN {
			np = n
			break
		}
	}
	if np == nil {
		p.ignore(e, "Ship is not at a named planet.")
		return
	}
	if p.alienHome(np) {
		p.ignore(e, "You may not colonize someone else's populated home planet!")
		return
	}
	reb, recovering, ok := p.rebuildAllowance(np)
	if !ok {
		p.ignore(e, "Installation not allowed on a healthy home planet!")
		return
	}

	var moved [3]string
	for i, item := range []int{model.CU, model.IU, model.AU} {
		n := sh.ItemQuantity[item]
		np.ItemQuantity[item] += n
		sh.ItemQuantity[item] = 0
		moved[i] = fmt.Sprintf("%d %s%s", n, model.ItemAbbr[item], plural(n))
	}
	p.str("    " + moved[0] + ", " + moved[1] + ", and " + moved[2] + " were transferred from " +
		shipNameTruncated(sh) + " to PL " + np.Name + ". ")

	var installed [2]string
	for i, item := range []int{model.IU, model.AU} {
		n := min(np.ItemQuantity[model.CU], np.ItemQuantity[item])
		if recovering {
			n = min(n, reb)
			reb -= n
		}
		np.ItemQuantity[model.CU] -= n
		np.ItemQuantity[item] -= n
		if item == model.IU {
			np.IUsToInstall += n
		} else {
			np.AUsToInstall += n
		}
		installed[i] = fmt.Sprintf("%d %s%s", n, model.ItemAbbr[item], plural(n))
	}
	p.str("Installation of " + installed[0] + " and " + installed[1] + " began on the planet.\n")
	checkPopulation(np)
}

// base runs a BASE order.
// fhc: do_BASE_command.
func (p *orderPhase) base(e orders.Entry) {
	o := e.Order.(orders.BaseOrder)
	count, original := o.Count, o.Count
	sc := e.Scanner()
	sc.SetPos(o.Rest)
	src, ok := p.getTransferPoint(sc)
	if !ok {
		sc.SetPos(o.Rest)
		sc.FixSeparator()
		if src, ok = p.getTransferPoint(sc); !ok {
			p.ignore(e, "Invalid source location in BASE command.")
			return
		}
	}

	var x, y, z, pn int
	if sh := src.ship; sh != nil {
		if sh.Status == model.UnderConstruction {
			p.ignore(e, shipNameTruncated(sh)+" is still under construction!")
			return
		}
		if sh.Status == model.ForcedJump || sh.Status == model.JumpedInCombat {
			p.ignore(e, "Ship jumped during combat and is still in transit.")
			return
		}
		if count == 0 {
			count = sh.ItemQuantity[model.SU]
		}
		if count == 0 {
			return
		}
		if sh.ItemQuantity[model.SU] < count {
			p.ignore(e, shipNameTruncated(sh)+" does not enough starbase units!")
			return
		}
		x, y, z, pn = sh.X, sh.Y, sh.Z, sh.PN
	} else {
		np := src.nampla
		if count == 0 {
			count = np.ItemQuantity[model.SU]
		}
		if count == 0 {
			return
		}
		if np.ItemQuantity[model.SU] < count {
			p.ignore(e, "PL "+np.Name+" does not have enough starbase units!")
			return
		}
		x, y, z, pn = np.X, np.Y, np.Z, np.PN
	}

	if a := sc.ClassAbbr(); a.Kind != orders.AbbrShip || a.Index != model.BA {
		p.ignore(e, "Invalid starbase name.")
		return
	}
	name := sc.Name()
	upper := upperASCII(name)
	var base, unused *model.Ship
	for _, sh := range p.sp.Ships {
		if sh.PN == 99 {
			unused = sh
			continue
		}
		if upperASCII(sh.Name) == upper {
			base = sh
			break
		}
	}
	newBase := base == nil
	if base != nil {
		if base.ShipType != model.Starbase {
			p.ignore(e, "Ship name already in use.")
			return
		}
		if base.X != x || base.Y != y || base.Z != z {
			p.ignore(e, "Starbase units and starbase are not at same X Y Z.")
			return
		}
	} else {
		base = unused
		if base == nil {
			base = &model.Ship{}
			deleteShip(base)
			p.sp.Ships = append(p.sp.Ships, base)
			p.sp.NumShips++
		}
		base.Name, base.X, base.Y, base.Z, base.PN = name, x, y, z, pn
		base.Status = model.InOrbit
		if pn == 0 {
			base.Status = model.InDeepSpace
		}
		base.ShipType, base.Class = model.Starbase, model.BA
		base.Tonnage, base.Age, base.RemainingCost = 0, -1, 0
	}

	// A starbase is not built in deep space where there are planets.
	if base.PN == 0 {
		for _, s := range p.w.Systems {
			if s.X != x || s.Y != y || s.Z != z {
				continue
			}
			if len(s.Planets) >= 1 {
				p.ignore(e, "Starbase cannot be built in deep space if there are planets available!")
				if newBase {
					deleteShip(base)
				}
				return
			}
			break
		}
	}

	maxTonnage := p.sp.TechLevel[model.MA] / 2
	tonnage := base.Tonnage + count
	if tonnage > maxTonnage && original == 0 {
		count = maxTonnage - base.Tonnage
		if count < 1 {
			if newBase {
				deleteShip(base)
			}
			return
		}
		tonnage = base.Tonnage + count
	}
	if tonnage > maxTonnage {
		p.ignore(e, "Maximum allowable tonnage exceeded.")
		if newBase {
			deleteShip(base)
		}
		return
	}

	if base.Tonnage == 0 {
		p.str("    " + shipNameTruncated(base) + " was constructed.\n")
	} else {
		base.Age = (base.Age*base.Tonnage - count) / tonnage // Weighted average.
		p.str("    Size of " + shipNameTruncated(base) + " was increased to " + commas(10000*tonnage) + " tons.\n")
	}
	base.Tonnage = tonnage
	if src.ship != nil {
		src.ship.ItemQuantity[model.SU] -= count
	} else {
		src.nampla.ItemQuantity[model.SU] -= count
	}
}

// capacity returns how much more a ship can carry.
func capacity(sh *model.Ship) int {
	c := sh.Tonnage
	switch sh.Class {
	case model.TR:
		c = (10 + sh.Tonnage/2) * sh.Tonnage
	case model.BA:
		c = 10 * sh.Tonnage
	}
	for i, n := range sh.ItemQuantity {
		c -= n * model.ItemCarryCapacity[i]
	}
	return c
}

// transfer runs a TRANSFER order.
// fhc: do_TRANSFER_command.
func (p *orderPhase) transfer(e orders.Entry) {
	o := e.Order.(orders.TransferOrder)
	item, count, original := o.Item, o.Count, o.Count
	sc := e.Scanner()
	sc.SetPos(o.Rest)
	src, ok := p.getTransferPoint(sc)
	if !ok {
		sc.SetPos(o.Rest)
		sc.FixSeparator()
		if src, ok = p.getTransferPoint(sc); !ok {
			p.ignore(e, "Invalid source location in TRANSFER command.")
			return
		}
	}

	// Is there a destination? Players sometimes leave out an obvious
	// source.
	bothArgs := false
	for i := sc.Pos(); ; i++ {
		c := byte(0)
		if line := sc.Line(); i < len(line) {
			c = line[i]
		}
		if c == ';' || c == '\n' || c == 0 {
			break
		}
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			bothArgs = true
			break
		}
	}

	var ship1, ship2 *model.Ship
	var np1, np2 *model.Nampla
	var x1, y1, z1 int
	var dst transferPoint
	needDestination := true
	planetSource := false
	if ship1 = src.ship; ship1 != nil {
		if ship1.Status == model.UnderConstruction {
			p.ignore(e, shipNameTruncated(ship1)+" is still under construction!")
			return
		}
		if ship1.Status == model.ForcedJump || ship1.Status == model.JumpedInCombat {
			p.ignore(e, "Ship jumped during combat and is still in transit.")
			return
		}
		x1, y1, z1 = ship1.X, ship1.Y, ship1.Z
		available := ship1.ItemQuantity[item]
		for {
			if count == 0 {
				count = available
			}
			if count == 0 {
				return
			}
			if available >= count || !bothArgs {
				break
			}
			if available == 0 {
				p.ignore(e, shipNameTruncated(ship1)+" does not have specified item(s)!")
				return
			}
			p.warn(e, fmt.Sprintf("Ship does not have %d units. Substituting %d for %d!", count, available, count))
			count = 0
		}
		if available < count {
			// The ship is the destination, and a planet where it is the
			// source: first one the ship is at, then any in the sector.
			for _, first := range []bool{true, false} {
				for _, np := range p.sp.Namplas {
					if np.X != ship1.X || np.Y != ship1.Y || np.Z != ship1.Z || (first && np.PN != ship1.PN) {
						continue
					}
					if np.ItemQuantity[item] < count {
						continue
					}
					np1, dst = np, transferPoint{ship: ship1}
					ship1, planetSource, needDestination = nil, true, false
					break
				}
				if !needDestination {
					break
				}
			}
			if needDestination {
				p.ignore(e, shipNameTruncated(src.ship)+" does not have specified item(s)!")
				return
			}
		}
	} else {
		np1 = src.nampla
		planetSource = true
		x1, y1, z1 = np1.X, np1.Y, np1.Z
		available := np1.ItemQuantity[item]
		for {
			if count == 0 {
				count = available
			}
			if count == 0 {
				return
			}
			if available >= count || !bothArgs {
				break
			}
			if available == 0 {
				p.ignore(e, "PL "+np1.Name+" does not have specified item(s)!")
				return
			}
			p.warn(e, fmt.Sprintf("Planet does not have %d units. Substituting %d for %d!", count, available, count))
			count = 0
		}
		if available < count {
			// The named planet is the destination, and another planet in
			// the sector that has the items is the source.
			for _, np := range p.sp.Namplas {
				if np.X != np1.X || np.Y != np1.Y || np.Z != np1.Z || np.ItemQuantity[item] < count {
					continue
				}
				dst, np1, needDestination = transferPoint{nampla: np1}, np, false
				break
			}
			if needDestination {
				p.ignore(e, "PL "+np1.Name+" does not have specified item(s)!")
				return
			}
		}
	}

	if needDestination {
		if dst, ok = p.getTransferPoint(sc); !ok {
			p.ignore(e, "Invalid destination location.")
			return
		}
	}

	var x2, y2, z2 int
	if ship2 = dst.ship; ship2 != nil {
		if ship2.Status == model.UnderConstruction {
			p.ignore(e, shipNameTruncated(ship2)+" is still under construction!")
			return
		}
		if ship2.Status == model.ForcedJump || ship2.Status == model.JumpedInCombat {
			p.ignore(e, "Ship jumped during combat and is still in transit.")
			return
		}
		room := capacity(ship2)
		carry := model.ItemCarryCapacity[item]
		for {
			if original == 0 {
				count = min(count, room/carry)
				if count == 0 {
					return
				}
			}
			if room >= count*carry {
				break
			}
			p.direct("! WARNING: " + e.Line + "! " + shipNameTruncated(ship2) + " does not have sufficient carrying capacity!" +
				fmt.Sprintf(" Changed %d to 0.\n", original))
			original = 0
		}
		x2, y2, z2 = ship2.X, ship2.Y, ship2.Z
	} else {
		np2 = dst.nampla
		x2, y2, z2 = np2.X, np2.Y, np2.Z
		if p.postArrival && np2.Status&model.Populated == 0 {
			p.ignore(e, "Destination planet must be populated for post-arrival TRANSFERs.")
			return
		}
	}

	if x1 != x2 || y1 != y2 || z1 != z2 {
		p.ignore(e, "Source and destination are not at same 'x y z' in TRANSFER command.")
		return
	}

	// A transfer between two planets may be detected by besiegers.
	siege1, siege2 := 0, 0
	duringSiege := planetSource && np2 != nil && (np1.SiegeEff != 0 || np2.SiegeEff != 0)
	if duringSiege {
		siege1 = max(np1.SiegeEff, -np1.SiegeEff)
		siege2 = max(np2.SiegeEff, -np2.SiegeEff)
	}

	items := " was transferred from "
	if count > 1 {
		items = "s were transferred from "
	}
	p.str(fmt.Sprintf("    %d %s%s", count, model.ItemName[item], items))
	switch {
	case ship1 != nil && ship2 != nil:
		ship1.ItemQuantity[item] -= count
		ship2.ItemQuantity[item] += count
		p.str(shipNameTruncated(ship1) + " to " + shipNameTruncated(ship2) + ".")
	case ship2 != nil:
		np1.ItemQuantity[item] -= count
		ship2.ItemQuantity[item] += count
		if item == model.CU {
			for i, np := range p.sp.Namplas {
				if np == np1 {
					ship2.LoadingPoint = i
					if i == 0 {
						ship2.LoadingPoint = 9999 // The home planet.
					}
					break
				}
			}
		}
		p.str("PL " + np1.Name + " to " + shipNameTruncated(ship2) + ".")
	case ship1 != nil:
		ship1.ItemQuantity[item] -= count
		np2.ItemQuantity[item] += count
		p.str(shipNameTruncated(ship1) + " to PL " + np2.Name + ".")
	default:
		np1.ItemQuantity[item] -= count
		np2.ItemQuantity[item] += count
		p.str("PL " + np1.Name + " to PL " + np2.Name)
		if duringSiege {
			p.str(" despite the siege")
		}
		p.str(".")
		if p.rnd(100) > siege1 && p.rnd(100) > siege2 {
			break
		}
		p.str(" However, the transfer was detected by the besiegers and the items were destroyed!!!")
		np2.ItemQuantity[item] -= count
		notified := map[int]bool{}
		for _, t := range p.w.Transactions {
			if t.Type != model.BesiegePlanet || t.X != np2.X || t.Y != np2.Y || t.Z != np2.Z || t.PN != np2.PN ||
				t.Number2 != p.sp.ID || notified[t.Number1] {
				continue
			}
			d := model.Transaction{
				Type: model.DetectionDuringSiege, Value: 4, Number1: count, Number2: item,
				Name1: np1.Name, Name2: np2.Name, Name3: p.sp.Name, Number3: t.Number1,
			}
			if siege1 <= siege2 {
				// The besieged planet is the destination.
				d.Value, d.Name1, d.Name2 = 5, np2.Name, np1.Name
			}
			p.w.Transactions = append(p.w.Transactions, d)
			notified[t.Number1] = true
		}
	}
	p.str("\n")
	if np1 != nil {
		checkPopulation(np1)
	}
	if np2 != nil {
		checkPopulation(np2)
	}
}
