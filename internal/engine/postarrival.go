package engine

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// The post-arrival phase: each species' START POST-ARRIVAL orders, run in
// species order once the ships have jumped and the planets have produced.
// Most of its orders are the pre-departure ones; its own are TEACH,
// TELESCOPE, TERRAFORM and AUTO. TECH is refused, as the C engine's call to
// do_TECH_command is commented out.
// fhc: postArrivalCommand and do_postarrival_orders in
// internal/game/postarrival.go, and the do_*_command routines they call.

// runPostArrival runs the post-arrival phase.
func runPostArrival(_ context.Context, st *PhaseState) error {
	p := &orderPhase{w: st.World, rand: st.Rand}
	g := orders.GrammarFor(orders.SectionPostArrival)
	for _, sp := range speciesInOrder(p.w) {
		o := st.SectionOrders(sp.ID, g)
		if !o.Found {
			// The C engine clears auto_orders for every species, but
			// saves only the species whose section it found.
			continue
		}
		sp.AutoOrders = false
		p.begin(sp)
		p.str("\nPost-arrival orders:\n")
		// A starbase's DestZ marks it as used as a telescope this turn.
		for _, sh := range sp.Ships {
			sh.DestZ = 0
		}
		for _, e := range o.Entries {
			p.run(e)
		}
	}
	return nil
}

// auto runs an AUTO order: the species' next orders are written for it.
func (p *orderPhase) auto() {
	p.sp.AutoOrders = true
	p.str("    An AUTO order was executed.\n")
}

// teach runs a TEACH order: it records the transfer of knowledge for the
// finish phase, without logging anything.
// fhc: do_TEACH_command.
func (p *orderPhase) teach(e orders.Entry) {
	o := e.Order.(orders.TeachOrder)
	// A level given before the technology is capped by the mining level:
	// the C engine has not read the technology yet.
	capTech := o.Tech
	if o.Reversed {
		capTech = model.MI
	}
	level := p.sp.TechLevel[capTech]
	if o.HasLevel {
		level = min(o.Level, level)
	}
	to := p.findSpecies(o.Species)
	if to == nil {
		p.ignore(e, "Invalid species name in TEACH command.")
		return
	}
	w, bit := contactMask(to.ID)
	if p.sp.Contact[w]&bit == 0 {
		p.ignore(e, "You can't TEACH a species you haven't met.")
		return
	}
	if p.sp.Enemy[w]&bit != 0 {
		p.ignore(e, "You can't TEACH an ENEMY.")
		return
	}
	p.w.Transactions = append(p.w.Transactions, model.Transaction{
		Type: model.KnowledgeTransfer, Donor: p.sp.ID, Recipient: to.ID,
		Value: o.Tech, Name1: p.sp.Name, Number3: level,
	})
}

// telescope runs a TELESCOPE order: a starbase with gravitic telescope
// units looks for alien colonies and ships within its range, and the aliens
// it observes may notice.
// fhc: do_TELESCOPE_command.
func (p *orderPhase) telescope(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	base, _ := p.findShipRef(o.Ship, o.Fix)
	if base == nil || base.ShipType != model.Starbase {
		p.ignore(e, "Invalid starbase name in TELESCOPE command.")
		return
	}
	if base.DestZ != 0 {
		p.ignore(e, "A starbase may only be given one TELESCOPE order per turn.")
		return
	}
	base.DestZ = 99
	rangePc := base.ItemQuantity[model.GT] / 2
	if rangePc < 1 {
		p.ignore(e, "Starbase is not carrying enough gravitic telescope units.")
		return
	}
	rangePc = min(rangePc, p.sp.TechLevel[model.GV]/10)
	maxDist2 := rangePc * rangePc

	// The places within range where there is something to observe, in the
	// order the C engine finds them.
	type loc struct{ x, y, z int }
	var locs []loc
	seen := map[loc]bool{}
	note := func(x, y, z int) {
		dx, dy, dz := base.X-x, base.Y-y, base.Z-z
		d2 := dx*dx + dy*dy + dz*dz
		if d2 == 0 || d2 > maxDist2 {
			return
		}
		if l := (loc{x, y, z}); !seen[l] {
			seen[l] = true
			locs = append(locs, l)
		}
	}
	visible := func(sh *model.Ship) bool {
		return sh.Status != model.UnderConstruction && sh.Status != model.OnSurface &&
			sh.ItemQuantity[model.FD] != sh.Tonnage
	}
	var aliens []*model.Species
	for _, alien := range speciesInOrder(p.w) {
		if alien == p.sp {
			continue
		}
		aliens = append(aliens, alien)
		for _, np := range alien.Namplas {
			if np.Status&model.Populated != 0 {
				note(np.X, np.Y, np.Z)
			}
		}
		for _, sh := range alien.Ships {
			if visible(sh) {
				note(sh.X, sh.Y, sh.Z)
			}
		}
	}

	p.str(fmt.Sprintf("\n  Results of operation of gravitic telescope by %s (location = %d %d %d, max range = %d parsecs):\n",
		shipNameTruncated(base), base.X, base.Y, base.Z, rangePc))
	found := false
	for _, l := range locs {
		locPrinted := false
		for _, alien := range aliens {
			namePrinted := false
			header := func() {
				if namePrinted {
					return
				}
				if !locPrinted {
					p.direct(fmt.Sprintf("\n    %d%3d%3d:\n", l.x, l.y, l.z))
					locPrinted, found = true, true
				}
				p.direct("      SP " + alien.Name + ":\n")
				namePrinted = true
			}
			for _, np := range alien.Namplas {
				if np.Status&model.Populated == 0 || np.X != l.x || np.Y != l.y || np.Z != l.z {
					continue
				}
				industry := np.MiBase + np.MaBase
				chance := p.sp.TechLevel[model.GV] + base.ItemQuantity[model.GT] + (industry-500)/20
				if np.Hiding != 0 || np.Hidden != 0 {
					chance /= 10
				}
				if p.rnd(100) > chance {
					continue
				}
				kind := "colony"
				switch {
				case np.Status&model.HomePlanet != 0:
					kind = "home"
				case np.Status&model.ResortColony != 0:
					kind = "resort"
				case np.Status&model.MiningColony != 0:
					kind = "mining"
				}
				c := p.w.RecordColonySeen(model.AlienColonySeen{
					SpeciesID: p.sp.ID, Turn: p.w.Galaxy.TurnNumber + 1, Source: model.ObservedByTelescope,
					X: l.x, Y: l.y, Z: l.z, PN: np.PN,
					AlienID: alien.ID, AlienName: alien.Name, Name: np.Name, Kind: kind,
					EconBase: approxEconBase(industry), HasEconBase: industry != 0,
				})
				header()
				p.direct(fmt.Sprintf("\t#%d: %s PL %s (%d)\n", c.PN, telescopeColonyLabels[c.Kind], c.Name, c.EconBase))
			}
			for _, sh := range alien.Ships {
				if sh.X != l.x || sh.Y != l.y || sh.Z != l.z || !visible(sh) {
					continue
				}
				chance := p.sp.TechLevel[model.GV] + base.ItemQuantity[model.GT] + sh.Tonnage - 10
				if sh.ShipType == model.Starbase {
					chance *= 2
				}
				if sh.Class == model.TR {
					chance = (3 * chance) / 2
				}
				if p.rnd(100) > chance {
					continue
				}
				ev := shipSeen(p.sp, alien, sh, p.w.Galaxy.TurnNumber+1, model.ObservedByTelescope, shipName(sh, false, true))
				if sh.ShipType == model.Starbase {
					ev.GTs = sh.ItemQuantity[model.GT]
				}
				ev = p.w.RecordShipSeen(ev)
				header()
				p.direct("\t" + ev.Designation)
				if ev.GTs > 0 {
					p.direct(fmt.Sprintf(" <- %d GTs installed!", ev.GTs))
				}
				p.direct("\n")
				detection := 2 * ev.GTs
				detection += 2 * (alien.TechLevel[model.GV] - p.sp.TechLevel[model.GV])
				if p.rnd(100) > detection {
					continue
				}
				p.w.Transactions = append(p.w.Transactions, model.Transaction{
					Type: model.TelescopeDetection, X: base.X, Y: base.Y, Z: base.Z,
					Number1: alien.ID, Name1: shipNameTruncated(sh),
				})
			}
		}
	}
	if found {
		p.str("\n")
	} else {
		p.str("    No alien ships or planets were detected.\n\n")
	}
}

// terraform runs a TERRAFORM order: each three terraforming plants of the
// colony remove a poisonous gas, add or adjust the required gas, or bring
// the temperature or pressure class a step closer to the home planet's.
// fhc: do_TERRAFORM_command.
func (p *orderPhase) terraform(e orders.Entry) {
	o := e.Order.(orders.TerraformOrder)
	pl, ok := p.location(o.Planet)
	np := pl.nampla
	if !ok || np == nil {
		p.ignore(e, "Invalid planet name in TERRAFORM command.")
		return
	}
	if np.Status&model.HomePlanet != 0 {
		p.ignore(e, "Terraforming may not be done on a home planet.")
		return
	}
	sp := p.sp
	cp, home := np.Planet, sp.HomePlanet()
	needed := lifeSupportNeeded(sp, home, cp)
	if needed == 0 {
		p.ignore(e, "Colony does not need to be terraformed.")
		return
	}
	plants := 0
	if o.HasCount {
		plants = o.Count
	}
	if plants == 0 {
		plants = np.ItemQuantity[model.TP]
	}
	plants = min(plants, needed) / 3 * 3
	if plants < 3 {
		p.ignore(e, "At least three TPs are needed to terraform.")
		return
	}
	if plants > np.ItemQuantity[model.TP] {
		p.ignore(e, "PL "+np.Name+" doesn't have that many TPs!")
		return
	}
	units := " Terraforming Unit"
	if plants != 1 {
		units += "s"
	}
	p.str(fmt.Sprintf("    PL %s was terraformed using %d%s.\n", np.Name, plants, units))
	np.ItemQuantity[model.TP] -= plants

	for ; plants > 1; plants -= 3 {
		if p.removePoison(cp) {
			continue
		}
		gotRequired, correct := 0, false
		for j := 0; j < 4; j++ {
			if cp.Gas[j] == sp.RequiredGas {
				gotRequired = j + 1
				if cp.GasPercent[j] >= sp.RequiredGasMin && cp.GasPercent[j] <= sp.RequiredGasMax {
					correct = true
				}
			}
		}
		if gotRequired != 0 && correct {
			switch {
			case cp.TemperatureClass > home.TemperatureClass:
				cp.TemperatureClass--
			case cp.TemperatureClass < home.TemperatureClass:
				cp.TemperatureClass++
			case cp.PressureClass > home.PressureClass:
				cp.PressureClass--
			case cp.PressureClass < home.PressureClass:
				cp.PressureClass++
			}
			continue
		}
		// Replace the required gas, or else the first empty slot, or else
		// the first gas.
		j := 0
		if gotRequired != 0 {
			j = gotRequired - 1
		} else {
			for i := 0; i < 4; i++ {
				if cp.GasPercent[i] == 0 {
					j = i
					break
				}
			}
		}
		cp.Gas[j] = sp.RequiredGas
		cp.GasPercent[j] = sp.RequiredGasMin + p.rndC(sp.RequiredGasMax-sp.RequiredGasMin)
		p.fixGases(cp)
	}
}

// removePoison removes the first of the planet's gases that is poisonous to
// the species, scanning as the C engine does, and reports whether it found
// one.
func (p *orderPhase) removePoison(cp *model.Planet) bool {
	for j := 0; j < 4; j++ {
		for i := 0; i < 6; i++ {
			if p.sp.PoisonGas[i] == cp.Gas[j] {
				cp.Gas[j], cp.GasPercent[j] = 0, 0
				p.fixGases(cp)
				return true
			}
		}
	}
	return false
}

// rndC is rnd as the C engine computes it for any max, including 0, for
// which it draws a number and returns 1.
func (p *orderPhase) rndC(max int) int {
	return int(((p.rand.Uint64()&0xFFFF)*uint64(max))>>16) + 1
}

// fixGases makes the planet's gas percentages add up to 100: it adds a
// random neutral gas to an atmosphere of only the required gas, or none, and
// otherwise changes the other gases at random.
// fhc: fix_gases.
func (p *orderPhase) fixGases(pl *model.Planet) {
	total := 0
	for i := 0; i < 4; i++ {
		total += pl.GasPercent[i]
	}
	if total == 100 {
		return
	}
	left := 100 - total
	addNeutral := true
	for i := 0; i < 4; i++ {
		if pl.GasPercent[i] != 0 && pl.Gas[i] != p.sp.RequiredGas {
			addNeutral = false
			break
		}
	}
	if addNeutral {
		for i := 0; i < 4; i++ {
			if pl.GasPercent[i] > 0 {
				continue
			}
			pl.Gas[i] = p.sp.NeutralGas[p.rnd(6)-1]
			pl.GasPercent[i] = left
			break
		}
		return
	}
	for left != 0 {
		i := p.rnd(4) - 1
		if pl.GasPercent[i] == 0 || pl.Gas[i] == p.sp.RequiredGas {
			continue
		}
		if left > 0 {
			j := left
			if left > 2 {
				j = p.rnd(left)
			}
			pl.GasPercent[i] += j
			left -= j
		} else {
			j := -left
			if -left > 2 {
				j = p.rnd(-left)
			}
			if j < pl.GasPercent[i] {
				pl.GasPercent[i] -= j
				left += j
			}
		}
	}
}
