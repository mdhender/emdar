package engine

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// The production phase: each species' START PRODUCTION orders, run in
// species order. A PRODUCTION order opens a planet's accounts: what its
// mining and manufacturing bases produce, less any siege, is its balance,
// and the orders that follow spend it, and economic units when the planet
// may, on items, ships, shipyards, research, upgrades, estimates, hiding
// and preparations for ambushes and interceptions. Planets given no
// PRODUCTION order produce at the end, and what a planet does not spend
// becomes economic units. Interceptions are made once a species' orders
// are done.
// fhc: productionCommand, productionPassSpecies and do_production_orders in
// internal/game/production.go, and the do_*_command routines they call.

// productionPhase is the state of the production phase: the order phase's,
// and what the C engine keeps in globals while it produces. Like the C
// globals, the producing planet and its accounts carry over from one
// species to the next until a PRODUCTION order replaces them.
type productionPhase struct {
	orderPhase
	grammar orders.Grammar
	// doing is set once production has started for the species
	// (doing_production); open is set while a planet's production has not
	// been ended (last_planet_produced).
	doing, open bool
	// np is the producing planet (nampla). A refused PRODUCTION order
	// leaves it at whichever planet the search for the name stopped at.
	np *model.Nampla
	// done marks the species' planets that have produced
	// (production_done).
	done []bool
	// The producing planet's accounts (money.c): what it may still spend,
	// how much of that may come from the species' economic units, and the
	// raw materials and production capacity behind it.
	balance, euLimit, rm, pc int
	// shipyardBuilt and shipyardCap are the planet's shipyard work this
	// turn.
	shipyardBuilt bool
	shipyardCap   int
	// tech is the species' tech levels as RESEARCH raises them
	// (sp_tech_level); they take effect after the species' orders.
	tech [6]int
	// intercepts are the interceptions prepared, one per star system.
	intercepts []*interception
	// tonnage is the tonnage the last ship class read gave (tonnage).
	tonnage int
	// newShips counts the ships each species gained this phase
	// (num_new_ships).
	newShips map[int]int
}

// interception is the amount a species has spent to intercept ships that
// jump into a star system.
type interception struct {
	x, y, z int
	amount  int
}

// maxNewShips is how many ships a species may start building in one turn
// (NUM_EXTRA_SHIPS).
const maxNewShips = 100

// runProduction runs the production phase.
func runProduction(_ context.Context, st *PhaseState) error {
	p := &productionPhase{
		orderPhase: orderPhase{w: st.World, rand: st.Rand},
		grammar:    orders.GrammarFor(orders.SectionProduction),
		newShips:   map[int]int{},
	}
	for _, sp := range speciesInOrder(p.w) {
		o := st.SectionOrders(sp.ID, p.grammar)
		if !o.Found {
			continue
		}
		p.begin(sp)
		p.direct("\nProduction orders:\n")
		p.direct(fmt.Sprintf("\n  Number of economic units at start of production: %d\n\n", sp.EconUnits))
		p.done = make([]bool, len(sp.Namplas))
		for _, np := range sp.Namplas {
			np.AutoIUs, np.AutoAUs, np.IUsNeeded, np.AUsNeeded = 0, 0, 0, 0
			p.np = np
		}
		p.intercepts = nil
		p.tech = sp.TechLevel
		p.doing = false
		for _, e := range o.Entries {
			p.run(e)
		}
		p.end()
		sp.TechLevel = p.tech
		for _, ic := range p.intercepts {
			p.intercept(ic)
		}
	}
	return nil
}

// end ends the species' orders: the planets that were given no PRODUCTION
// order produce, and production on the last planet ends.
func (p *productionPhase) end() {
	for i, np := range p.sp.Namplas {
		if p.done[i] {
			continue
		}
		p.done[i] = true
		if np.Status&model.DisbandedColony != 0 || np.MiBase+np.MaBase == 0 {
			continue
		}
		p.startProduction()
		p.np = np
		p.produce()
	}
	p.transferBalance()
}

// run runs one order of the section.
func (p *productionPhase) run(e orders.Entry) {
	if _, ok := p.grammar.Verbs[e.Verb]; !ok {
		p.direct(e.Err.(*orders.IgnoredError).Log())
		return
	}
	switch e.Verb {
	case orders.Production:
		p.production(e)
		return
	case orders.Ally, orders.Enemy, orders.Neutral:
	default:
		if !p.doing {
			p.ignore(e, "Missing PRODUCTION order!")
			return
		}
	}
	// BUILD and RESEARCH read some numbers only after checks that may
	// refuse them, so unless the parser refused them they keep their
	// numbers themselves.
	deferred := false
	switch e.Order.(type) {
	case orders.BuildOrder, orders.ResearchOrder:
		deferred = e.Err == nil
	}
	if vr, ok := e.Order.(orders.ValueReader); ok && !deferred {
		if v, ok := vr.LastValue(); ok {
			p.value = v
		}
	}
	if e.Err != nil {
		if o, ok := e.Order.(orders.BuildOrder); ok && o.Args.Ship.Class.Kind == orders.AbbrShip {
			p.tonnage = o.Args.Ship.Class.Tonnage
		}
		p.direct(e.Err.(*orders.IgnoredError).Log())
		return
	}
	switch e.Verb {
	case orders.Ally:
		p.ally(e)
	case orders.Enemy, orders.Neutral:
		p.declare(e)
	case orders.Ambush:
		p.ambush(e)
	case orders.Build, orders.Continue, orders.Ibuild, orders.Icontinue:
		p.build(e)
	case orders.Develop:
		p.develop(e)
	case orders.Estimate:
		p.estimate(e)
	case orders.Hide:
		p.hide(e)
	case orders.Intercept:
		p.prepareIntercept(e)
	case orders.Recycle:
		p.recycle(e)
	case orders.Research:
		p.research(e)
	case orders.Shipyard:
		p.shipyard(e)
	case orders.Upgrade:
		p.upgrade(e)
	}
}

// startProduction ends production on the planet before, if it is still
// open, and marks production as started.
func (p *productionPhase) startProduction() {
	if p.doing {
		if p.open {
			p.transferBalance()
			p.open = false
		}
		p.str("\n")
	}
	p.doing = true
}

// production runs a PRODUCTION order.
// fhc: do_PRODUCTION_command.
func (p *productionPhase) production(e orders.Entry) {
	p.startProduction()
	if e.Err != nil {
		p.direct(e.Err.(*orders.IgnoredError).Log())
		return
	}
	name := upperASCII(e.Order.(orders.ProductionOrder).Planet)
	found := -1
	for i, np := range p.sp.Namplas {
		p.np = np
		if np.PN != 99 && upperASCII(np.Name) == name {
			found = i
			break
		}
	}
	if found < 0 {
		p.ignore(e, "Invalid planet name in PRODUCTION command.")
		return
	}
	if p.done[found] {
		p.ignore(e, "More than one PRODUCTION command for planet.")
		return
	}
	p.done[found] = true
	if p.np.Status&model.DisbandedColony != 0 {
		p.ignore(e, "Production orders cannot be given for a disbanded colony!")
		return
	}
	p.produce()
}

// produce opens the producing planet's accounts and logs its production;
// a mining or resort colony turns its production straight into economic
// units. Then it takes what any siege of the planet costs it.
func (p *productionPhase) produce() {
	np, sp := p.np, p.sp
	p.open = true
	p.shipyardBuilt = false
	p.shipyardCap = np.Shipyards
	mining := np.Status&model.MiningColony != 0
	resort := !mining && np.Status&model.ResortColony != 0
	special := mining || resort
	planet := np.Planet

	// A fleet that costs too much starts riots.
	j := (sp.FleetPercentCost - 10000) / 100
	if p.rnd(100) <= j {
		p.str("!!! WARNING! Riots on PL " + np.Name + " due to excessive and unpopular military build-up reduced ")
		i := 0
		if mining || !special {
			i = p.rnd(j)
			p.str(fmt.Sprintf("mining base by %d percent ", i))
			np.MiBase -= i * np.MiBase / 100
		}
		if resort || !special {
			if i != 0 {
				p.str("and ")
			}
			i = p.rnd(j)
			p.str(fmt.Sprintf("manufacturing base by %d percent", i))
			np.MaBase -= i * np.MaBase / 100
		}
		p.str("!\n\n")
	}

	penalty := 0
	if ls := lifeSupportNeeded(sp, sp.HomePlanet(), planet); ls != 0 {
		penalty = 100 * ls / sp.TechLevel[model.LS]
	}
	rms := 10 * sp.TechLevel[model.MI] * np.MiBase / planet.MiningDifficulty
	rms -= penalty * rms / 100
	rms = (planet.EconEfficiency*rms + 50) / 100
	if special {
		// Raw materials left on a mining colony cannot be used, and a
		// resort colony has no balance.
		p.rm = 0
	} else {
		p.rm = rms + np.ItemQuantity[model.RM]
	}
	p.pc = sp.TechLevel[model.MA] * np.MaBase / 10
	p.pc -= penalty * p.pc / 100
	p.pc = (planet.EconEfficiency*p.pc + 50) / 100
	p.balance = min(p.rm, p.pc)

	fleet := min(sp.FleetPercentCost, 10000)
	forSiege := 0
	if special {
		p.euLimit = 0
	} else {
		// Only the raw materials left over may be recycled.
		np.ItemQuantity[model.RM] = p.rm - p.balance
		p.balance -= (fleet*p.balance + 5000) / 10000
		p.rm, p.pc, forSiege = p.balance, p.balance, p.balance
		switch {
		case np.Status&model.HomePlanet == 0:
			p.euLimit = p.balance
		case sp.HpOriginalBase != 0:
			p.euLimit = 4 * p.balance // The home planet was bombed.
		default:
			p.euLimit = sp.EconUnits
		}
	}

	p.str("  Start of production on PL " + np.Name + ".")
	if !special {
		p.str(fmt.Sprintf(" (Initial balance is %d.)", p.balance))
	}
	p.str("\n")

	if special {
		var made int
		if mining {
			made = 2 * rms / 3
			p.str("    Mining colony ")
		} else {
			made = 2 * p.pc / 3
			p.str("    Resort colony ")
		}
		made -= (fleet*made + 5000) / 10000
		p.str(fmt.Sprintf("%s generated %d economic units.\n", np.Name, made))
		forSiege = made
		sp.EconUnits += made
		if mining {
			planet.MiningDifficulty += rms / 150
		}
	}

	p.siege(forSiege, special)
}

// siege takes what the sieges of the producing planet cost it: each
// besieging species gets a share of the economic units lost. Ships under
// construction may be found and destroyed, and a colony overrun by the
// besiegers' own colonists on the planet is assimilated.
func (p *productionPhase) siege(forSiege int, special bool) {
	np, sp := p.np, p.sp
	np.SiegeEff = 0
	besieged := false
	ships := 0
	total := 0
	enemyHere := false
	alienPop := 0
	var eff, popHere [model.MaxSpecies + 1]int
	var alien *model.Species
	alienNumber := 0
	newAlien := false
	for _, t := range p.w.Transactions {
		if t.Type != model.BesiegePlanet || t.X != np.X || t.Y != np.Y || t.Z != np.Z || t.PN != np.PN || t.Number2 != sp.ID {
			continue
		}
		if alienNumber != t.Number1 {
			alienNumber = t.Number1
			alien = p.w.SpeciesByNumber(alienNumber)
			newAlien = true
		}
		var ash *model.Ship
		for _, sh := range alien.Ships {
			if sh.PN != 99 && sh.Name == t.Name3 {
				ash = sh
				break
			}
		}
		// The ship may have jumped away, self-destructed or been recycled.
		if ash == nil || ash.X != np.X || ash.Y != np.Y || ash.Z != np.Z || ash.Class == model.TR {
			continue
		}
		if !besieged {
			p.str("\n    WARNING! PL " + np.Name + " is under siege by the following:\n      ")
			besieged = true
		}
		if ships > 0 {
			p.str(", ")
		}
		ships++
		if newAlien {
			p.str(alien.Name + " ")
			newAlien = false
			for _, an := range alien.Namplas {
				if an.X != np.X || an.Y != np.Y || an.Z != np.Z || an.PN != np.PN {
					continue
				}
				// Population that counts for detection and assimilation;
				// a base over 200.0 counts only 5%.
				pop := an.MiBase + an.MaBase + an.IUsToInstall + an.AUsToInstall
				if pop > 2000 {
					pop = (pop-2000)/20 + 2000
				}
				if pop > 0 {
					enemyHere = true
					popHere[alienNumber] = pop
					alienPop += pop
				} else if an.PopUnits+an.ItemQuantity[model.CU]+an.ItemQuantity[model.PD] > 0 {
					enemyHere = true
				}
				if an.ItemQuantity[model.PD] == 0 {
					continue
				}
				p.str("planetary defenses of PL " + an.Name + ", ")
				n := 4 * an.ItemQuantity[model.PD] / 5
				n = n * alien.TechLevel[model.ML] / (sp.TechLevel[model.ML] + 1)
				total += n
				eff[alienNumber] += n
			}
		}
		p.str(shipNameTruncated(ash))

		// A ship besieging several planets splits its effect.
		planets := 0
		for _, u := range p.w.Transactions {
			if u.Type == model.BesiegePlanet && u.Number1 == alienNumber && u.Name3 == ash.Name {
				planets++
			}
		}
		n := 4 * ash.Tonnage
		if ash.ShipType == model.Starbase {
			n = ash.Tonnage // A quarter of a ship's.
		}
		n = n * alien.TechLevel[model.ML] / (sp.TechLevel[model.ML] + 1)
		n /= planets
		total += n
		eff[alienNumber] += n
	}
	if !besieged {
		return
	}
	p.str(".\n")

	pct := -9999 // A new colony with nothing installed yet.
	if np.MiBase+np.MaBase != 0 {
		pct = 2500 * total / ((sp.TechLevel[model.MI]*np.MiBase + sp.TechLevel[model.MA]*np.MaBase) / 10)
	}
	switch {
	case pct > 95:
		pct = 95
	case pct == -9999:
		p.str("      However, although planet is populated, it has no economic base.\n\n")
		return
	case pct < 1:
		p.str("      However, because of the weakness of the siege, it was completely ineffective!\n\n")
		return
	}
	np.SiegeEff = pct
	if enemyHere {
		np.SiegeEff = -pct
	}
	p.str(fmt.Sprintf("      The siege is approximately %d%% effective.\n", pct))

	lost := pct * forSiege / 100
	stolen := 0
	for a := 1; a <= model.MaxSpecies; a++ {
		if eff[a] < 1 {
			continue
		}
		alien := p.w.SpeciesByNumber(a)
		n := eff[a] * lost / total
		if n < 1 {
			continue
		}
		stolen += n
		were := " was"
		if n > 1 {
			were = "s were"
		}
		p.str(fmt.Sprintf("      %d economic unit%s lost and 25%% of the amount was transferred to SP %s.\n", n, were, alien.Name))
		p.w.Transactions = append(p.w.Transactions, model.Transaction{
			Type: model.SiegeEUTransfer, Donor: sp.ID, Recipient: a, Value: n / 4,
			X: np.X, Y: np.Y, Z: np.Z, Number1: pct,
			Name1: sp.Name, Name2: alien.Name, Name3: np.Name,
		})
	}
	p.str("\n")
	if special {
		sp.EconUnits -= stolen
	} else {
		p.checkBounced(stolen)
	}
	if !enemyHere {
		return
	}

	// Ships under construction may be found by the besiegers.
	for _, sh := range sp.Ships {
		if sh.Status != model.UnderConstruction || sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z || sh.PN != np.PN {
			continue
		}
		if p.rnd(100) > pct {
			continue
		}
		p.str("      " + shipNameTruncated(sh) + ", under construction when the siege began, was detected by the besiegers and destroyed!\n")
		deleteShip(sh)
	}

	if np.Status&model.HomePlanet != 0 || alienPop < 1 {
		return
	}
	pop := np.MiBase + np.MaBase + np.IUsToInstall + np.AUsToInstall
	if pop > 2000 {
		pop = (pop-2000)/20 + 2000
	}
	if pop/alienPop >= 5 || pct < 95 {
		return
	}
	p.str("      PL " + np.Name + " has become assimilated by the besieging species and is no longer under your control.\n\n")
	ib := np.MiBase + np.IUsToInstall
	ab := np.MaBase + np.AUsToInstall
	for a := 1; a <= model.MaxSpecies; a++ {
		n := popHere[a]
		if n < 1 {
			continue
		}
		yards := n * np.Shipyards / alienPop
		ibs := n * ib / alienPop
		ib -= ibs
		abs := n * ab / alienPop
		ab -= abs
		if ibs == 0 && abs == 0 {
			continue
		}
		p.w.Transactions = append(p.w.Transactions, model.Transaction{
			Type: model.Assimilation, Value: a, X: np.X, Y: np.Y, Z: np.Z, PN: np.PN,
			Number1: ibs / 2, Number2: abs / 2, Number3: yards,
			Name1: sp.Name, Name2: np.Name,
		})
	}
	p.balance, p.euLimit, p.rm, p.pc = 0, 0, 0, 0
	*np = model.Nampla{Name: np.Name, X: np.X, Y: np.Y, Z: np.Z, PN: np.PN, Status: model.Colony,
		Message: np.Message, Special: np.Special, AutoIUs: np.AutoIUs, AutoAUs: np.AutoAUs,
		IUsNeeded: np.IUsNeeded, AUsNeeded: np.AUsNeeded, Planet: np.Planet}
}

// checkBounced pays amount from the balance, drawing on the species'
// economic units for what the balance lacks if the planet may. It reports
// true, and pays nothing, if there is not enough.
// fhc: check_bounced.
func (p *productionPhase) checkBounced(amount int) bool {
	if amount > p.balance {
		take := amount - p.balance
		if take > p.euLimit || take > p.sp.EconUnits {
			return true
		}
		p.sp.EconUnits -= take
		p.euLimit -= take
		p.balance = amount
	}
	switch {
	case p.rm >= amount && p.pc >= amount:
		p.rm -= amount
		p.pc -= amount
	case p.rm >= amount:
		p.rm -= p.pc
		p.pc = 0
	case p.pc >= amount:
		p.pc -= p.rm
		p.rm = 0
	default:
		n := min(p.rm, p.pc)
		p.rm -= n
		p.pc -= n
	}
	p.balance -= amount
	return false
}

// maxFunds is the most an order may spend: the balance, and the economic
// units the planet may draw on.
func (p *productionPhase) maxFunds() int {
	return min(p.sp.EconUnits, p.euLimit) + p.balance
}

// transferBalance ends production on the producing planet: what it did not
// spend becomes economic units, and raw materials it did not use stay on
// the planet.
// fhc: transfer_balance.
func (p *productionPhase) transferBalance() {
	np := p.np
	n := 0
	s := "  End of production on PL " + np.Name + "."
	if np.Status&(model.MiningColony|model.ResortColony) == 0 {
		n = min(p.rm, p.pc)
		s += fmt.Sprintf(" (Ending balance is %d.)", n)
	}
	p.direct(s + "\n")
	p.sp.EconUnits += n
	p.rm -= n
	np.ItemQuantity[model.RM] += p.rm
	p.balance = 0
}

// namplaIndex returns where a colony is among the species' planets as a
// ship's loading or unloading point: 9999 for the home planet.
func (p *productionPhase) namplaIndex(np *model.Nampla) int {
	for i, n := range p.sp.Namplas {
		if n == np && i > 0 {
			return i
		}
	}
	return 9999
}

// notifyBesiegers tells each species besieging the producing planet that
// it saw what was built there: PDs (what 3) or a ship (what 2).
func (p *productionPhase) notifyBesiegers(what int, ship string) {
	np := p.np
	notified := map[int]bool{}
	for i := 0; i < len(p.w.Transactions); i++ {
		t := p.w.Transactions[i]
		if t.Type != model.BesiegePlanet || t.X != np.X || t.Y != np.Y || t.Z != np.Z || t.PN != np.PN || t.Number2 != p.sp.ID {
			continue
		}
		if notified[t.Number1] {
			continue
		}
		notified[t.Number1] = true
		p.w.Transactions = append(p.w.Transactions, model.Transaction{
			Type: model.DetectionDuringSiege, Value: what,
			Name1: np.Name, Name2: ship, Name3: p.sp.Name, Number3: t.Number1,
		})
	}
}

// ambush runs an AMBUSH order.
// fhc: do_AMBUSH_command.
func (p *productionPhase) ambush(e orders.Entry) {
	cost, ok := p.spend(e, "Besieged planet cannot ambush!")
	if !ok {
		return
	}
	p.np.UseOnAmbush += cost
	p.str(fmt.Sprintf("    Spent %d in preparation for an ambush.\n", cost))
}

// spend pays for an AMBUSH or INTERCEPT order. A besieged planet cannot
// give either; besieged is the refusal.
func (p *productionPhase) spend(e orders.Entry, besieged string) (int, bool) {
	cost := e.Order.(orders.SpendOrder).Amount
	if cost == 0 {
		cost = p.balance
		p.value = cost
	}
	if cost == 0 {
		return 0, false
	}
	if p.np.SiegeEff != 0 {
		p.ignore(e, besieged)
		return 0, false
	}
	if p.checkBounced(cost) {
		p.ignore(e, "Insufficient funds to execute order.")
		return 0, false
	}
	return cost, true
}

// prepareIntercept runs an INTERCEPT order. Planets in the same star system
// pool what they spend.
// fhc: do_INTERCEPT_command.
func (p *productionPhase) prepareIntercept(e orders.Entry) {
	cost, ok := p.spend(e, "Besieged planet cannot INTERCEPT!")
	if !ok {
		return
	}
	p.str(fmt.Sprintf("    Preparations were made for an interception at a cost of %d.\n", cost))
	np := p.np
	for _, ic := range p.intercepts {
		if ic.x == np.X && ic.y == np.Y && ic.z == np.Z {
			ic.amount += cost
			return
		}
	}
	p.intercepts = append(p.intercepts, &interception{x: np.X, y: np.Y, z: np.Z, amount: cost})
}

// intercept destroys, while the money lasts, enemy and field-distorted
// ships that jumped into the star system this turn, picked at random. It
// stops at the first ship it cannot pay for or that is too large.
// fhc: handle_intercept.
func (p *productionPhase) intercept(ic *interception) {
	type target struct {
		owner *model.Species
		ship  *model.Ship
	}
	var targets []target
	for _, alien := range speciesInOrder(p.w) {
		if alien.ID == p.sp.ID {
			continue
		}
		enemy := model.ContactBit(p.sp.Enemy, alien.ID-1)
		for _, sh := range alien.Ships {
			if sh.PN == 99 || sh.JustJumped == 0 || sh.JustJumped == 50 { // 50: the ship moved.
				continue
			}
			if sh.X != ic.x || sh.Y != ic.y || sh.Z != ic.z {
				continue
			}
			if !enemy && sh.ItemQuantity[model.FD] != sh.Tonnage {
				continue
			}
			targets = append(targets, target{alien, sh})
		}
	}
	for left := len(targets); left > 0; {
		i := p.rnd(len(targets)) - 1
		sh := targets[i].ship
		if sh == nil {
			continue // Already destroyed.
		}
		cost := 100 * sh.Tonnage
		if sh.Class == model.TR {
			cost /= 10
		}
		if cost > ic.amount {
			break
		}
		// Only a ship that came through a natural wormhole may be large.
		if sh.JustJumped != 99 && (sh.Tonnage > 20 || (sh.Class != model.TR && sh.Tonnage > 5)) {
			break
		}
		ic.amount -= cost
		name := shipNameTruncated(sh)
		s := "\n! " + name
		cargo := 0
		for j, n := range sh.ItemQuantity {
			if n <= 0 {
				continue
			}
			if cargo == 0 {
				s += " (cargo: "
			} else {
				s += ","
			}
			cargo++
			s += fmt.Sprintf("%d %s", n, model.ItemAbbr[j])
		}
		if cargo > 0 {
			s += ")"
		}
		s += fmt.Sprintf(", owned by SP %s, was successfully intercepted and destroyed in sector %d %d %d.\n",
			targets[i].owner.Name, sh.X, sh.Y, sh.Z)
		p.str(s)
		p.w.Transactions = append(p.w.Transactions, model.Transaction{
			Type: model.ShipMishap, Value: 1, Number1: targets[i].owner.ID, Name1: name,
		})
		deleteShip(sh)
		targets[i].ship = nil
		left--
	}
}

// hide runs a HIDE order: the producing colony hides from other species.
// A mining colony pays from the species' economic units.
// fhc: do_HIDE_command.
func (p *productionPhase) hide(e orders.Entry) {
	np := p.np
	switch {
	case np.Status&model.HomePlanet != 0:
		p.ignore(e, "You may not HIDE a home planet.")
		return
	case np.Status&model.ResortColony != 0:
		p.ignore(e, "You may not HIDE a resort colony.")
		return
	case np.SiegeEff != 0:
		p.ignore(e, "Besieged planet cannot HIDE!")
		return
	}
	cost := (np.MiBase + np.MaBase) / 10
	if np.Status&model.MiningColony != 0 {
		if cost > p.sp.EconUnits {
			p.ignore(e, "Mining colony does not have sufficient EUs to hide.")
			return
		}
		p.sp.EconUnits -= cost
	} else if p.checkBounced(cost) {
		p.ignore(e, "Insufficient funds to execute order.")
		return
	}
	np.Hiding = 1
	p.str(fmt.Sprintf("    Spent %d hiding this colony.\n", cost))
}

// shipyard runs a SHIPYARD order. The new shipyard can be used from next
// turn.
// fhc: do_SHIPYARD_command.
func (p *productionPhase) shipyard(e orders.Entry) {
	np := p.np
	if np.Status&(model.MiningColony|model.ResortColony) != 0 {
		p.ignore(e, "You may not build shipyards on a mining or resort colony!")
		return
	}
	if p.shipyardBuilt {
		p.ignore(e, "Only one shipyard can be built per planet per turn!")
		return
	}
	cost := 10 * p.sp.TechLevel[model.MA]
	if p.checkBounced(cost) {
		p.ignore(e, "Insufficient funds to execute order.")
		return
	}
	np.Shipyards++
	p.shipyardBuilt = true
	p.str(fmt.Sprintf("    Spent %d to increase shipyard capacity by 1.\n", cost))
}

// estimate runs an ESTIMATE order: a guess at another species' tech
// levels, closer the more advanced the species is than it.
// fhc: do_ESTIMATE_command.
func (p *productionPhase) estimate(e orders.Entry) {
	alien := p.findSpecies(e.Order.(orders.EstimateOrder).Species)
	if alien == nil {
		p.ignore(e, "Invalid species name in ESTIMATE command.")
		return
	}
	if w, bit := contactMask(alien.ID); p.sp.Contact[w]&bit == 0 {
		p.ignore(e, "You can't do an estimate of a species you haven't met.")
		return
	}
	if p.checkBounced(25) {
		p.ignore(e, "Insufficient funds to execute order.")
		return
	}
	var est [6]int
	for i := range est {
		maxError := max(alien.TechLevel[i]-p.sp.TechLevel[i], 1)
		est[i] = alien.TechLevel[i] + p.rnd(2*maxError+1) - (maxError + 1)
		if alien.TechLevel[i] == 0 || est[i] < 0 {
			est[i] = 0
		}
	}
	p.str(fmt.Sprintf("    Estimate of the technology of SP %s (government name '%s', government type '%s'):\n"+
		"      MI = %d, MA = %d, ML = %d, GV = %d, LS = %d, BI = %d.\n",
		alien.Name, alien.GovtName, alien.GovtType, est[0], est[1], est[2], est[3], est[4], est[5]))
}

// research runs a RESEARCH order. Knowledge the species was given is
// learned first, at a discount; the rest goes to experience.
// fhc: do_RESEARCH_command.
func (p *productionPhase) research(e orders.Entry) {
	o := e.Order.(orders.ResearchOrder)
	if !o.Reversed && o.HasAmount {
		p.value = o.Amount
	}
	tech := o.Tech
	if p.sp.TechKnowledge[tech] == 0 && p.tech[tech] == 0 {
		p.ignore(e, "Zero level can only be raised via TECH or TEACH.")
		return
	}
	if o.Reversed && o.HasAmount {
		p.value = o.Amount
	}
	if !o.HasAmount || o.Amount < 0 {
		p.ignore(e, "Invalid or missing amount to spend!")
		return
	}
	cost := o.Amount
	for {
		if cost == 0 {
			cost = p.balance
			p.value = cost
		}
		if cost == 0 {
			return
		}
		if !p.checkBounced(cost) {
			break
		}
		funds := p.maxFunds()
		if funds <= 0 {
			p.ignore(e, "Insufficient funds to execute order.")
			return
		}
		p.warn(e, fmt.Sprintf("Insufficient funds. Substituting %d for %d.", funds, cost))
		cost = funds
		p.value = cost
	}
	left, spent := cost, 0
	from := p.tech[tech]
	level := from
	for level < p.sp.TechKnowledge[tech] {
		n := level * level
		n -= n / 4 // 25% discount.
		if left < n {
			break
		}
		left -= n
		spent += n
		level++
	}
	if level > from {
		p.str(fmt.Sprintf("    Spent %d raising %s tech level from %d to %d using transferred knowledge.\n",
			spent, model.TechName[tech], from, level))
		p.tech[tech] = level
	}
	if left == 0 {
		return
	}
	p.sp.TechEps[tech] += left
	p.str(fmt.Sprintf("    Spent %d on %s research.\n", left, model.TechName[tech]))
}

// originalCost returns what a ship cost to build.
func originalCost(sh *model.Ship) int {
	cost := model.ShipCost[sh.Class]
	if sh.Class == model.TR || sh.ShipType == model.Starbase {
		cost *= sh.Tonnage
	}
	if sh.ShipType == model.SubLight {
		cost = 3 * cost / 4
	}
	return cost
}

// recycle runs a RECYCLE order.
// fhc: do_RECYCLE_command.
func (p *productionPhase) recycle(e orders.Entry) {
	o := e.Order.(orders.RecycleOrder)
	np, sp := p.np, p.sp
	if !o.Items {
		p.exactShip = true
		sh, _ := p.findShipRef(o.Ship, 0)
		switch {
		case sh == nil:
			p.ignore(e, "Ship to be recycled does not exist.")
			return
		case sh.JustJumped != 0:
			p.ignore(e, "Ship just jumped and is still in transit.")
			return
		case sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z || sh.PN != np.PN:
			p.ignore(e, "Ship is not at the production planet.")
			return
		}
		cost := originalCost(sh)
		value := 3 * cost * (60 - sh.Age) / 200
		if sh.Status == model.UnderConstruction {
			value = (cost - sh.RemainingCost) / 2
		}
		sp.EconUnits += value
		if np.Status&model.HomePlanet != 0 {
			p.euLimit += value
		}
		name := shipNameTruncated(sh)
		s := fmt.Sprintf("    %s was recycled, generating %d economic units", name, value)
		cargo := false
		for i, n := range sh.ItemQuantity {
			if n > 0 {
				np.ItemQuantity[i] += n
				cargo = true
			}
		}
		if cargo {
			s += ". Cargo onboard " + name + " was first transferred to PL " + np.Name
		}
		p.str(s + ".\n")
		deleteShip(sh)
		return
	}

	item, n := o.Item, o.Count
	if n == 0 {
		n = np.ItemQuantity[item]
		p.value = n
	}
	if n == 0 {
		return
	}
	if n > np.ItemQuantity[item] {
		p.ignore(e, "Attempt to recycle more items than are available.")
		return
	}
	var value int
	switch item {
	case model.TP:
		value = n * model.ItemCost[item] / (2 * sp.TechLevel[model.BI])
	case model.RM:
		value = n / 5
	default:
		value = n * model.ItemCost[item] / 2
	}
	np.ItemQuantity[item] -= n
	if item == model.PD || item == model.CU {
		np.PopUnits += n
	}
	sp.EconUnits += value
	if np.Status&model.HomePlanet != 0 {
		p.euLimit += value
	}
	were := " was"
	if n > 1 {
		were = "s were"
	}
	p.str(fmt.Sprintf("    %d %s%s recycled, generating %d economic units.\n", n, model.ItemName[item], were, value))
}

// upgrade runs an UPGRADE order: lower a ship's age. Each 40th of its cost
// takes off a year.
// fhc: do_UPGRADE_command.
func (p *productionPhase) upgrade(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	np := p.np
	sh, sc := p.shipOrderShip(e, o.Ship, o.Fix)
	switch {
	case sh == nil:
		p.ignore(e, "Ship to be upgraded does not exist.")
		return
	case sh.JustJumped != 0:
		p.ignore(e, "Ship just jumped and is still in transit.")
		return
	case sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z:
		p.ignore(e, "Item to be upgraded is not in the same sector as the production planet.")
		return
	case sh.Status == model.UnderConstruction:
		p.ignore(e, "Item to be upgraded is still under construction.")
		return
	case sh.Age < 1:
		p.ignore(e, "Ship or starbase is too new to upgrade.")
		return
	}
	cost := originalCost(sh)
	v, given := p.getValue(sc)
	reduction := sh.Age
	amount := 0
	if given {
		amount = v
		if v == 0 {
			amount = p.balance
		}
		reduction = 40 * amount / cost
	}
	for {
		if reduction < 1 {
			if p.value == 0 {
				return
			}
			p.ignore(e, "Amount specified is not enough to do an upgrade.")
			return
		}
		reduction = min(reduction, sh.Age)
		amount = (reduction*cost + 39) / 40
		if !p.checkBounced(amount) {
			break
		}
		funds := p.maxFunds()
		if funds <= 0 {
			p.ignore(e, "Insufficient funds to execute order.")
			return
		}
		if given {
			p.warn(e, fmt.Sprintf("Insufficient funds. Substituting %d for %d.", funds, p.value))
		}
		amount = funds
		reduction = 40 * amount / cost
	}
	from := sh.Age
	sh.Age -= reduction
	p.str(fmt.Sprintf("    %s was upgraded from age %d to age %d at a cost of %d.\n", shipNameTruncated(sh), from, sh.Age, amount))
}

// startDevLog logs the start of what a DEVELOP order built.
// fhc: start_dev_log.
func (p *productionPhase) startDevLog(cus, ius, aus int) {
	s := fmt.Sprintf("    %d Colonist Unit%s", cus, plural(cus))
	if ius+aus != 0 {
		if ius > 0 {
			if aus == 0 {
				s += " and "
			} else {
				s += ", "
			}
			s += fmt.Sprintf("%d Colonial Mining Unit%s", ius, plural(ius))
		}
		if aus > 0 {
			if ius > 0 {
				s += ","
			}
			s += fmt.Sprintf(" and %d Colonial Manufacturing Unit%s", aus, plural(aus))
		}
	}
	p.str(s + " were built")
}

// develop runs a DEVELOP order.
// fhc: do_DEVELOP_command.
func (p *productionPhase) develop(e orders.Entry) {
	o := e.Order.(orders.DevelopOrder)
	np, sp := p.np, p.sp
	funds := p.maxFunds()
	specified := -1
	if o.HasLimit {
		if o.Limit == 0 {
			funds = p.balance
		} else {
			specified = o.Limit
			if o.Limit <= funds {
				funds = o.Limit
			} else {
				p.warn(e, fmt.Sprintf("Insufficient funds. Substituting %d for %d.", funds, o.Limit))
				if funds == 0 {
					return
				}
			}
		}
	}

	// A home planet may be developed only while it recovers from bombing.
	healthyHome := func(n *model.Nampla) bool {
		if n.Status&model.HomePlanet == 0 {
			return false
		}
		reb := sp.HpOriginalBase - (n.MiBase + n.MaBase)
		if reb <= 0 {
			p.ignore(e, "You can only DEVELOP a home planet if it is recovering from bombing.")
			return true
		}
		funds = min(funds, reb)
		return false
	}

	if !o.More {
		// For the producing planet itself.
		if healthyHome(np) {
			return
		}
		cus := np.PopUnits
		if 2*cus > funds {
			cus = funds / 2
		}
		if cus <= 0 {
			return
		}
		ib := np.MiBase + np.IUsToInstall
		ab := np.MaBase + np.AUsToInstall
		md := np.Planet.MiningDifficulty
		denom := 100 + md
		aus := (100*(cus+ib) - md*ab + denom/2) / denom
		ius := cus - aus
		if ius < 0 {
			aus, ius = cus, 0
		}
		if aus < 0 {
			ius, aus = cus, 0
		}
		if p.checkBounced(cus + aus + ius) {
			p.ignore(e, "Internal error. Please notify GM!")
			return
		}
		np.PopUnits -= cus
		np.ItemQuantity[model.CU] += cus
		np.ItemQuantity[model.IU] += ius
		np.ItemQuantity[model.AU] += aus
		np.AutoIUs += ius
		np.AutoAUs += aus
		p.startDevLog(cus, ius, aus)
		p.str(".\n")
		checkPopulation(np)
		return
	}

	sc := e.Scanner()
	sc.SetPos(o.Rest)
	pl, ok := p.getLocation(sc)
	if !ok || pl.nampla == nil {
		sc.SetPos(o.Rest)
		sc.FixSeparator()
		pl, ok = p.getLocation(sc)
	}
	colony := pl.nampla
	if !ok || colony == nil {
		p.ignore(e, "Invalid planet name in DEVELOP command.")
		return
	}
	if healthyHome(colony) {
		return
	}

	// Whether it is a mining or resort colony, or can build its own IUs
	// and AUs. Its status is not set until the finish phase.
	home := sp.HomePlanet()
	cp := colony.Planet
	ls := lifeSupportNeeded(sp, home, cp)
	ni := colony.MiBase + colony.IUsToInstall
	na := colony.MaBase + colony.AUsToInstall
	mining, resort := false, false
	production := 0
	switch {
	case ni > 0 && na == 0:
		mining = true
	case na > 0 && ni == 0 && ls <= 6 && cp.Gravity <= home.Gravity:
		resort = true
	default:
		rms := 10 * sp.TechLevel[model.MI] * ni / cp.MiningDifficulty
		pc := sp.TechLevel[model.MA] * na / 10
		penalty := 0
		if ls != 0 {
			penalty = 100 * ls / sp.TechLevel[model.LS]
		}
		rms -= penalty * rms / 100
		pc -= penalty * pc / 100
		production = min(rms, pc)
		// In case there is more than one DEVELOP order for the colony.
		production -= colony.IUsNeeded + colony.AUsNeeded
	}

	load := sc.HasMore()
	var sh *model.Ship
	var room, cus, ius, aus int
	if load {
		if sh = p.getShip(sc); sh == nil {
			p.ignore(e, "Ship to be loaded does not exist!")
			return
		}
		room = capacity(sh)
		if room <= 0 {
			p.ignore(e, shipNameTruncated(sh)+" was already full and could take no more cargo!")
			return
		}
		if room > funds {
			room = funds
			if funds != specified {
				p.direct("! WARNING: " + e.Line)
				p.direct(fmt.Sprintf("! Insufficient funds to completely fill %s!\n! Will use all remaining funds (= %d).\n",
					shipNameTruncated(sh), room))
			}
		}
	} else {
		if np.X != colony.X || np.Y != colony.Y || np.Z != colony.Z {
			p.ignore(e, "Colony and producing planet are not in the same sector.")
			return
		}
		cus = np.PopUnits
		if 2*cus > funds {
			cus = funds / 2
		}
	}

	// fewCUs warns that the planet has fewer people than the ship takes.
	fewCUs := func(sep string) {
		if cus <= np.PopUnits {
			return
		}
		needed := cus
		cus = np.PopUnits
		p.direct(fmt.Sprintf("! WARNING: %s! Insufficient available population! %d CUs are needed%sonly %d can be built.\n",
			e.Line, needed, sep, cus))
	}
	cusOnly := false
	switch {
	case mining || resort:
		if load {
			cus = room / 2
			fewCUs(" to fill ship but ")
		}
		if mining {
			ius = cus
		} else {
			aus = cus
		}
	default:
		if load {
			if production >= room {
				// The colony can build its own IUs and AUs.
				cus, cusOnly = room, true
			} else {
				cus = room / 2
			}
			fewCUs(" to fill ship, but\n!   ")
		}
		i := 100 + cp.MiningDifficulty
		aus = (100*cus + (i+1)/2) / i
		ius = cus - aus
	}
	if cus <= 0 {
		return
	}

	amount := cus + ius + aus
	if load && cusOnly {
		amount = cus
	}
	if p.checkBounced(amount) {
		p.ignore(e, "Internal error. Notify GM!")
		return
	}
	if load && cusOnly {
		p.startDevLog(cus, 0, 0)
	} else {
		p.startDevLog(cus, ius, aus)
	}
	p.str(" for PL " + colony.Name)
	np.PopUnits -= cus

	if !load {
		colony.ItemQuantity[model.CU] += cus
		colony.ItemQuantity[model.IU] += ius
		colony.ItemQuantity[model.AU] += aus
		colony.AutoIUs += ius
		colony.AutoAUs += aus
		p.str(" and transferred to PL " + colony.Name + ".\n")
		checkPopulation(colony)
		return
	}
	if cusOnly {
		colony.IUsNeeded += ius
		colony.AUsNeeded += aus
	}
	dest := &np.ItemQuantity
	if np.X == sh.X && np.Y == sh.Y && np.Z == sh.Z {
		dest = &sh.ItemQuantity
		sh.UnloadingPoint = p.namplaIndex(colony)
		sh.LoadingPoint = p.namplaIndex(np)
	}
	dest[model.CU] += cus
	if !cusOnly {
		dest[model.IU] += ius
		dest[model.AU] += aus
	}
	if dest == &sh.ItemQuantity {
		p.str(" and transferred to " + shipNameTruncated(sh) + ".\n")
	} else {
		p.str(" but will remain on the planet's surface because " + shipNameTruncated(sh) + " is not in the same sector..\n")
	}
}
