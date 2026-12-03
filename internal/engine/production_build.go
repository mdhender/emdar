package engine

import (
	"fmt"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// build runs a BUILD, CONTINUE, IBUILD or ICONTINUE order.
// fhc: do_BUILD_command.
func (p *productionPhase) build(e orders.Entry) {
	o := e.Order.(orders.BuildOrder)
	sc := e.Scanner()
	args := o.Args
	var to *model.Species
	if o.Interspecies() {
		sc.SetPos(o.Fix)
		if to = p.getSpecies(sc); to == nil {
			sc.SetPos(o.Fix)
			sc.FixSeparator()
			if to = p.getSpecies(sc); to == nil {
				p.ignore(e, "Invalid species name.")
				return
			}
		}
		if p.sp.TechLevel[model.MA] < 25 {
			p.ignore(e, "MA tech level must be at least 25 to do interspecies construction.")
			return
		}
		w, bit := contactMask(to.ID)
		if p.sp.Contact[w]&bit == 0 {
			p.ignore(e, "You can't do interspecies construction for a species you haven't met.")
			return
		}
		if p.sp.Enemy[w]&bit != 0 {
			p.ignore(e, "You can't do interspecies construction for an ENEMY.")
			return
		}
		var reason string
		args, reason = orders.ReadBuildArgs(sc, o.Continuing())
		if args.Ship.Class.Kind == orders.AbbrShip {
			p.tonnage = args.Ship.Class.Tonnage
		}
		if args.Items {
			p.value = args.Count
		}
		if reason != "" {
			p.ignore(e, reason)
			return
		}
	} else if args.Items {
		p.value = args.Count
	}
	if args.Items {
		p.buildItems(e, sc, args, to)
		return
	}
	sc.SetPos(args.Rest)
	p.buildShip(e, sc, args.Ship, to, o.Continuing())
}

// getSpecies reads a species' name and returns the species, or nil.
func (p *orderPhase) getSpecies(sc *orders.Scanner) *model.Species {
	sp, end := p.findSpeciesRef(sc.NameRef())
	sc.SetPos(end)
	return sp
}

// siegeEffect returns how effective a siege of the producing planet is.
func (p *productionPhase) siegeEffect() int { return abs(p.np.SiegeEff) }

// buildItems builds items on the producing planet, for the species or, if
// to is set, for another species. Items the species builds for itself may
// go on to a ship or planet in the same sector.
func (p *productionPhase) buildItems(e orders.Entry, sc *orders.Scanner, a orders.BuildArgs, to *model.Species) {
	np, sp := p.np, p.sp
	item, n, original := a.Item, a.Count, a.Count
	if to != nil && (item == model.PD || item == model.CU) {
		p.ignore(e, "You cannot build CUs or PDs for another species.")
		return
	}
	// The X items need a technology no species has.
	tech := model.ItemCriticalTech[item]
	if tech >= len(sp.TechLevel) || sp.TechLevel[tech] < model.ItemTechRequirement[item] {
		p.ignore(e, "Insufficient tech level to build item.")
		return
	}
	unit := model.ItemCost[item]
	if item == model.TP {
		unit /= sp.TechLevel[tech]
	}
	if n == 0 {
		n = p.balance / unit
	}
	if n == 0 {
		return
	}
	if n < 0 {
		p.ignore(e, "Meaningless item count.")
		return
	}
	people := 0
	if item == model.CU || item == model.PD {
		if np.PopUnits < n {
			switch {
			case original == 0:
				if n = np.PopUnits; n == 0 {
					return
				}
			case np.PopUnits > 0:
				p.warn(e, fmt.Sprintf("Insufficient available population units. Substituting %d for %d.", np.PopUnits, n))
				n = np.PopUnits
			default:
				p.ignore(e, "Insufficient available population units.")
				return
			}
		}
		people = n
	}

	var cost, premium int
	for {
		cost = n * unit
		premium = 0
		if to != nil {
			premium = (cost + 9) / 10
		}
		cost += premium
		if !p.checkBounced(cost) {
			break
		}
		if to != nil && original == 0 {
			if n--; n < 1 {
				return
			}
			continue
		}
		n = p.maxFunds() / unit
		if to != nil {
			n -= (n + 9) / 10
		}
		if n <= 0 {
			p.ignore(e, "Insufficient funds to execute order.")
			return
		}
		p.warn(e, fmt.Sprintf("Insufficient funds. Substituting %d for %d.", n, original))
	}

	np.ItemQuantity[item] += n
	np.PopUnits -= people
	were := " was"
	if n > 1 {
		were = "s were"
	}
	s := fmt.Sprintf("    %d %s%s produced", n, model.ItemName[item], were)
	if to != nil {
		s += " for SP " + to.Name
	}
	if unit != 1 || premium != 0 {
		s += fmt.Sprintf(" at a cost of %d", cost)
	}
	p.str(s)

	// PDs built under siege may be found and destroyed.
	if item == model.PD && p.rnd(100) <= p.siegeEffect() {
		p.str(". However, they were detected and destroyed by the besiegers!!!\n")
		np.ItemQuantity[model.PD] = 0
		p.notifyBesiegers(3, "")
		return
	}

	if to == nil {
		sc.SetPos(a.Rest)
		var populate *model.Nampla
		if dst, ok := p.getTransferPoint(sc); ok {
			if sh := dst.ship; sh != nil {
				if sh.X == np.X && sh.Y == np.Y && sh.Z == np.Z && sh.Status != model.UnderConstruction {
					built := n
					if room := capacity(sh); n*model.ItemCarryCapacity[item] > room {
						n = room / model.ItemCarryCapacity[item]
					}
					sh.ItemQuantity[item] += n
					np.ItemQuantity[item] -= n
					s := " and "
					if built > n {
						s += fmt.Sprintf("%d of them ", n)
					}
					if n == 1 {
						s += "was"
					} else {
						s += "were"
					}
					p.str(s + " transferred to " + shipNameTruncated(sh))
					if item == model.CU && n > 0 {
						sh.LoadingPoint = p.namplaIndex(np)
					}
				}
			} else if d := dst.nampla; d.X == np.X && d.Y == np.Y && d.Z == np.Z && np.SiegeEff == 0 && d.SiegeEff == 0 {
				d.ItemQuantity[item] += n
				np.ItemQuantity[item] -= n
				p.str(" and transferred to PL " + d.Name)
				populate = d
			}
		}
		p.str(".\n")
		if populate != nil {
			checkPopulation(populate)
		}
		return
	}
	p.str(".\n")

	// The items go to the other species' colony on the planet, which is
	// made if it has none.
	var colony, unused *model.Nampla
	for _, c := range to.Namplas {
		if c.PN == 99 {
			unused = c
		}
		if c.X == np.X && c.Y == np.Y && c.Z == np.Z && c.PN == np.PN {
			colony = c
			break
		}
	}
	if colony == nil {
		if colony = unused; colony == nil {
			colony = &model.Nampla{}
			to.Namplas = append(to.Namplas, colony)
			to.NumNamplas++
		}
		colony.Name, colony.X, colony.Y, colony.Z, colony.PN = np.Name, np.X, np.Y, np.Z, np.PN
		colony.Planet = np.Planet
		colony.Status = model.Colony
	}
	np.ItemQuantity[item] -= n
	colony.ItemQuantity[item] += n
	p.w.Transactions = append(p.w.Transactions, model.Transaction{
		Type: model.InterspeciesConstruction, Donor: sp.ID, Recipient: to.ID, Value: 1,
		Number1: n, Number2: item, Number3: cost, Name1: sp.Name, Name2: colony.Name,
	})
}

// buildShip starts, continues or finishes building a ship, or builds or
// enlarges a starbase, at the producing planet. A ship built for another
// species (to) is handed over as soon as it is built.
func (p *productionPhase) buildShip(e orders.Entry, sc *orders.Scanner, spec orders.ShipSpec, to *model.Species, continuing bool) {
	np, sp := p.np, p.sp
	var sh *model.Ship
	cost, given := spec.Cost, spec.HasCost
	if continuing {
		start := sc.Pos()
		if sh = p.readShip(sc); sh == nil {
			sc.SetPos(start)
			sc.FixSeparator()
			sh = p.readShip(sc)
		}
		if sh != nil {
			cost, given = sc.Value()
		} else {
			sc.SetPos(start)
			var reason string
			spec, reason = orders.ReadShipSpec(sc)
			if spec.Class.Kind == orders.AbbrShip {
				p.tonnage = spec.Class.Tonnage
			}
			if reason != "" {
				p.ignore(e, reason)
				return
			}
			cost, given = spec.Cost, spec.HasCost
		}
	} else {
		p.tonnage = spec.Class.Tonnage
	}

	var unused *model.Ship
	if sh == nil {
		name := upperASCII(spec.Name)
		for _, s := range sp.Ships {
			if s.PN == 99 {
				unused = s
				continue
			}
			if upperASCII(s.Name) == name {
				sh = s
				break
			}
		}
	}

	newShip := false
	if sh != nil {
		// BUILD may have been written for CONTINUE.
		if (sh.Status == model.UnderConstruction || sh.ShipType == model.Starbase) &&
			sh.X == np.X && sh.Y == np.Y && sh.Z == np.Z && sh.PN == np.PN {
			continuing = true
		}
		if (sh.Status != model.UnderConstruction && sh.ShipType != model.Starbase) || !continuing {
			p.ignore(e, "Ship name already in use.")
			return
		}
	} else {
		// CONTINUE names a ship that does not exist: probably misspelled.
		if continuing {
			p.ignore(e, "Invalid ship name.")
			return
		}
		if sh = unused; sh == nil {
			if p.newShips[sp.ID] >= maxNewShips {
				if p.newShips[sp.ID] != 9999 {
					p.ignore(e, fmt.Sprintf("You cannot build more than %d ships per turn!", maxNewShips))
					p.newShips[sp.ID] = 9999
				}
				return
			}
			sh = &model.Ship{}
			deleteShip(sh)
		}
		newShip = true
		class := spec.Class.Index
		sh.Name, sh.X, sh.Y, sh.Z, sh.PN = spec.Name, np.X, np.Y, np.Z, np.PN
		sh.Status = model.UnderConstruction
		switch {
		case class == model.BA:
			sh.ShipType, sh.Status = model.Starbase, model.InOrbit
		case spec.Class.SubLight:
			sh.ShipType = model.SubLight
		default:
			sh.ShipType = model.FTL
		}
		sh.Class = class
		sh.Age = -1
		if sh.ShipType != model.Starbase {
			sh.Tonnage = p.tonnage
		}
		sh.RemainingCost = model.ShipCost[class]
		if class == model.TR {
			sh.RemainingCost = model.ShipCost[model.TR] * p.tonnage
		}
		if sh.ShipType == model.SubLight {
			sh.RemainingCost = 3 * sh.RemainingCost / 4
		}
		sh.JustJumped = 0
	}
	// discard puts back a ship slot the order took, when it is refused.
	discard := func(reason string) {
		p.ignore(e, reason)
		if newShip {
			deleteShip(sh)
		}
	}

	starbase := sh.ShipType == model.Starbase
	if given {
		p.value = cost
	}
	argument := cost
	if given {
		if to != nil && !starbase {
			p.ignore(e, "Amount to spend may not be specified.")
			return
		}
		if cost == 0 {
			cost = p.balance
			if starbase {
				cost -= cost % model.ShipCost[model.BA]
			}
			if cost < 1 {
				if newShip {
					deleteShip(sh)
				}
				return
			}
		}
		if cost < 1 {
			discard("Amount specified is meaningless.")
			return
		}
		if starbase && cost%model.ShipCost[model.BA] != 0 {
			discard(fmt.Sprintf("Amount spent on starbase must be multiple of %d.", model.ShipCost[model.BA]))
			return
		}
	} else {
		if starbase {
			discard("Amount to spend MUST be specified for starbase.")
			return
		}
		cost = sh.RemainingCost
	}

	maxTonnage := sp.TechLevel[model.MA] / 2
	increase := 0
	if starbase {
		increase = cost / model.ShipCost[model.BA]
		p.tonnage = sh.Tonnage + increase
		if p.tonnage > maxTonnage && argument == 0 {
			increase = maxTonnage - sh.Tonnage
			if increase < 1 {
				return
			}
			p.tonnage = sh.Tonnage + increase
			cost = increase * model.ShipCost[model.BA]
		}
	}
	if p.tonnage > maxTonnage {
		discard("Maximum allowable tonnage exceeded.")
		return
	}
	if sh.ShipType == model.FTL && sp.TechLevel[model.GV] < 1 {
		discard("Gravitics tech needed to build FTL ship!")
		return
	}
	if !starbase && cost > sh.RemainingCost {
		cost = sh.RemainingCost
	}
	if p.shipyardCap < 1 {
		discard("Shipyard capacity exceeded!")
		return
	}

	// Building for another species costs a tenth more.
	premium, total := 0, 0
	if to != nil {
		total = model.ShipCost[sh.Class]
		if sh.Class == model.TR || starbase {
			total *= p.tonnage
		}
		if sh.ShipType == model.SubLight {
			total = 3 * total / 4
		}
		premium = (total + 9) / 10
	}
	if p.checkBounced(cost + premium) {
		discard("Insufficient funds to execute order.")
		return
	}
	p.shipyardCap--

	siege := p.siegeEffect()
	if starbase && siege > 0 {
		p.str("    Your attempt to build " + shipNameTruncated(sh) + " was detected by the besiegers and the starbase was destroyed!!!\n")
		p.notifyBesiegers(2, shipNameTruncated(sh))
		deleteShip(sh)
		return
	}

	name := shipNameTruncated(sh)
	s := "    "
	if starbase {
		if sh.Tonnage == 0 {
			s += name + " was constructed"
		} else {
			sh.Age = (sh.Age*sh.Tonnage - increase) / p.tonnage // Weighted average.
			s += "Size of " + name + " was increased to " + commas(10000*p.tonnage) + " tons"
		}
		sh.Tonnage = p.tonnage
	} else {
		sh.RemainingCost -= cost
		switch {
		case sh.RemainingCost == 0 && continuing:
			s += "Construction finished on " + name
		case sh.RemainingCost == 0:
			s += name + " was constructed"
		case continuing:
			s += "Construction continued on " + name
		default:
			s += "Construction started on " + name
		}
		if sh.RemainingCost == 0 {
			sh.Status = model.OnSurface
		}
	}
	s += fmt.Sprintf(" at a cost of %d", cost+premium)
	if to != nil {
		s += " for SP " + to.Name
	}
	p.str(s + ".")
	if newShip && unused == nil {
		p.newShips[sp.ID]++
		sp.Ships = append(sp.Ships, sh)
		sp.NumShips++
	}

	if p.rnd(100) <= siege {
		p.str(" However, the work was detected by the besiegers and the ship was destroyed!!!")
		p.notifyBesiegers(2, shipNameTruncated(sh))
		deleteShip(sh)
	}
	p.str("\n")
	if to == nil {
		return
	}

	cargo := false
	for i, n := range sh.ItemQuantity {
		if n > 0 {
			np.ItemQuantity[i] += n
			sh.ItemQuantity[i] = 0
			cargo = true
		}
	}
	if cargo {
		p.str("      Forgotten cargo on the ship was first transferred to the planet.\n")
	}

	// Hand the ship over.
	var given2 *model.Ship
	for _, s := range to.Ships {
		if s.PN == 99 {
			given2 = s
			break
		}
	}
	if given2 == nil {
		given2 = &model.Ship{}
		to.Ships = append(to.Ships, given2)
		to.NumShips++
		p.newShips[to.ID]++
	}
	*given2 = *sh
	given2.Status = model.InOrbit
	deleteShip(sh)
	p.w.Transactions = append(p.w.Transactions, model.Transaction{
		Type: model.InterspeciesConstruction, Donor: sp.ID, Recipient: to.ID, Value: 2,
		Number3: total + premium, Name1: sp.Name, Name2: shipNameTruncated(given2),
	})
}

// readShip reads one of the species' ships, as getShip does, and keeps
// the tonnage its class gives.
func (p *productionPhase) readShip(sc *orders.Scanner) *model.Ship {
	start := sc.Pos()
	ref := sc.NameRef()
	if ref.Abbr.Kind == orders.AbbrShip {
		p.tonnage = ref.Abbr.Tonnage
	}
	sh, end := p.findShipRef(ref, start)
	sc.SetPos(end)
	return sh
}
