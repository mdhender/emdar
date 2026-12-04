package engine

import (
	"context"
	"fmt"
	"slices"

	"github.com/mdhender/emdar/internal/model"
)

// The finish phase: end-of-turn bookkeeping, with no orders. It advances the
// turn number and raises mining difficulty; then, species by species, it
// logs the events other phases recorded as transactions (mishaps, transfers
// received, sieges, landings, messages), salvages disbanded colonies, raises
// tech levels, grows or shrinks each colony's population, installs units and
// ages ships. Last it updates economic efficiency and the locations index,
// adds the aliens each species now shares a system with to its contacts, and
// works out each species' fleet maintenance cost.
//
// On the first turn only the messages are delivered, along with the turn
// number, mining difficulty, economic efficiency and locations.
//
// Like the C engine, the phase does not save the transactions, so the ones it
// reads are left as they were. Tech transfers are not handled: nothing
// records them, as the C engine's TECH order is disabled.
// fhc: finishCommand in internal/game/finish.go.

// hpAvailablePop is the population a home planet makes available each turn.
const hpAvailablePop = 1500

// finishPhase is the state of the finish phase while it handles one species.
type finishPhase struct {
	orderPhase
	tr []model.Transaction
	// header is set once the species' "Other events" header is logged.
	header bool
	// econBase is the total economic base of the colonies on each planet.
	econBase map[*model.Planet]int
}

// runFinish runs the finish phase.
func runFinish(_ context.Context, st *PhaseState) error {
	w := st.World
	f := &finishPhase{
		orderPhase: orderPhase{w: w, rand: st.Rand},
		tr:         slices.Clone(w.Transactions),
		econBase:   map[*model.Planet]int{},
	}
	w.Galaxy.TurnNumber++
	first := w.Galaxy.TurnNumber == 1
	for _, s := range w.Systems {
		for _, pl := range s.Planets {
			pl.MiningDifficulty += pl.MdIncrease
			pl.MdIncrease = 0
		}
	}

	for _, sp := range speciesInOrder(w) {
		f.begin(sp)
		f.header = false
		if !first {
			f.finishSpecies()
		}
		f.deliverMessages()
	}

	for _, s := range w.Systems {
		for _, pl := range s.Planets {
			pl.EconEfficiency = econEfficiency(f.econBase[pl])
		}
	}
	w.Locations = buildLocations(w)
	recordSectorSightings(w, w.Galaxy.TurnNumber)
	if first {
		return nil
	}
	for _, sp := range speciesInOrder(w) {
		f.updateContacts(sp)
		sp.FleetCost, sp.FleetPercentCost = fleetCost(sp)
	}
	return nil
}

// event logs the "Other events" header before the species' first event.
func (f *finishPhase) event() {
	if !f.header {
		f.str("\nOther events:\n")
		f.header = true
	}
}

// finishSpecies does the end-of-turn bookkeeping of one species, in the
// order the C engine does it.
func (f *finishPhase) finishSpecies() {
	sp := f.sp
	f.logMishaps()
	for _, np := range sp.Namplas {
		if np.Status&model.DisbandedColony != 0 {
			f.salvage(np)
		}
	}
	f.receiveEUs()
	for _, t := range f.tr {
		if t.Type == model.AlienJumpPortalUsage && t.Number1 == sp.ID {
			f.event()
			f.str("  " + t.Name1 + " " + t.Name2 + " used jump portal " + t.Name3 + ".\n")
		}
	}
	for _, t := range f.tr {
		if t.Type == model.TelescopeDetection && t.Number1 == sp.ID {
			f.w.RecordTelescopeNotice(model.TelescopeNotice{
				SpeciesID: sp.ID, Turn: f.w.Galaxy.TurnNumber, ShipName: t.Name1, X: t.X, Y: t.Y, Z: t.Z,
			})
			f.event()
			f.str(fmt.Sprintf("! %s detected the operation of an alien gravitic telescope at x = %d, y = %d, z = %d.\n",
				t.Name1, t.X, t.Y, t.Z))
		}
	}
	for tech := model.MI; tech <= model.BI; tech++ {
		f.raiseTechLevel(tech)
	}
	for tech := model.MI; tech <= model.BI; tech++ {
		if sp.TechLevel[tech] > sp.InitTechLevel[tech] {
			f.newHighTechItems(tech, sp.InitTechLevel[tech], sp.TechLevel[tech])
		}
		sp.InitTechLevel[tech] = sp.TechLevel[tech]
	}
	f.receiveKnowledge()

	home := sp.HomePlanet()
	for _, np := range sp.Namplas {
		if np.PN != 99 {
			f.finishColony(np, home)
		}
	}
	for _, sh := range sp.Ships {
		if sh.PN == 99 {
			continue
		}
		sh.ArrivedViaWormhole = 0
		if sh.JustJumped == 99 {
			sh.ArrivedViaWormhole = 1
		}
		sh.JustJumped = 0
		if sh.Status != model.UnderConstruction {
			sh.Age = min(sh.Age+1, 49)
		}
	}
	f.logLandingRequests()
	f.logConstruction()
	f.logSiegeDetections()
}

// logMishaps logs the species' ships that were lost or mis-jumped, or used
// a fail-safe jump unit.
func (f *finishPhase) logMishaps() {
	for _, t := range f.tr {
		if t.Type != model.ShipMishap || t.Number1 != f.sp.ID {
			continue
		}
		f.event()
		f.str("  !!! " + t.Name1)
		switch {
		case t.Value < 3:
			f.str(" disappeared without a trace, cause unknown!\n")
		case t.Value == 3:
			f.str(fmt.Sprintf(" mis-jumped to %d %d %d!\n", t.X, t.Y, t.Z))
		default:
			f.str(" had a jump mishap! A fail-safe jump unit was expended.\n")
		}
	}
}

// salvage turns a disbanded colony, with the ships on its surface and the
// starbases in its orbit, into economic units, and deletes it.
func (f *finishPhase) salvage(np *model.Nampla) {
	sp := f.sp
	eus := 0
	for _, sh := range sp.Ships {
		if sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z || sh.PN != np.PN {
			continue
		}
		if sh.ShipType != model.Starbase && sh.Status == model.InOrbit {
			continue
		}
		for i := range np.ItemQuantity {
			np.ItemQuantity[i] += sh.ItemQuantity[i]
		}
		cost := model.ShipCost[sh.Class]
		if sh.Class == model.TR || sh.ShipType == model.Starbase {
			cost *= sh.Tonnage
		}
		if sh.ShipType == model.SubLight {
			cost = (3 * cost) / 4
		}
		if sh.Status == model.UnderConstruction {
			eus += (cost - sh.RemainingCost) / 4
		} else {
			eus += (3 * cost * (60 - sh.Age)) / 400
		}
		deleteShip(sh)
	}
	for i, n := range np.ItemQuantity {
		switch {
		case i == model.RM:
			eus += n / 10
		case n > 0:
			cost := n * model.ItemCost[i]
			if i == model.TP {
				if sp.TechLevel[model.BI] > 0 {
					cost /= sp.TechLevel[model.BI]
				} else {
					cost /= 100
				}
			}
			eus += cost / 4
		}
	}
	sp.EconUnits += eus
	f.event()
	f.str(fmt.Sprintf("  PL %s was disbanded, generating %d economic units in salvage.\n", np.Name, eus))
	*np = model.Nampla{Name: "Unused", PN: 99}
}

// receiveEUs logs the economic units the species received, and pays it
// those taken by siege or looting. Transfers by order were paid when the
// order ran.
func (f *finishPhase) receiveEUs() {
	for _, t := range f.tr {
		if t.Recipient != f.sp.ID ||
			t.Type != model.EUTransfer && t.Type != model.SiegeEUTransfer && t.Type != model.LootingEUTransfer {
			continue
		}
		if t.Type != model.EUTransfer {
			f.sp.EconUnits += t.Value
		}
		f.event()
		f.str(fmt.Sprintf("  %d economic units were received from SP %s", t.Value, t.Name1))
		switch t.Type {
		case model.SiegeEUTransfer:
			f.str(fmt.Sprintf(" as a result of your successful siege of their PL %s. The siege was %d%% effective", t.Name3, t.Number1))
		case model.LootingEUTransfer:
			f.str(" as a result of your looting their PL " + t.Name3)
		}
		f.str(".\n")
	}
}

// raiseTechLevel spends the species' experience points in a technology on
// raising its level, partly at random, and gives the level a 1 in 6 chance
// of rising on its own.
func (f *finishPhase) raiseTechLevel(tech int) {
	sp := f.sp
	old := sp.TechLevel[tech]
	level := old
	maxLevel := 9999
	if eps := sp.TechEps[tech]; eps != 0 {
		// The increase there would be with no randomness.
		left, j := eps, old
		for ; left >= j*j; j++ {
			left -= j * j
		}
		// Very heavy research would raise a high level too far.
		if old > 50 {
			maxLevel = j + 1
		}
		// Half the increase is certain, the rest is random.
		for i := 0; i < (j-old)/2; i++ {
			eps -= level * level
			level++
		}
		for eps >= level {
			eps -= level
			n := level
			if roll := f.rnd(16 * n); roll >= 8*n && roll <= 8*n+15 {
				level = n + 1
			}
		}
		sp.TechEps[tech] = eps
	}
	if old > 0 && f.rnd(6) == 6 {
		level++
	}
	level = min(level, maxLevel)
	if level > old {
		f.event()
		f.str(fmt.Sprintf("  %s tech level rose from %d to %d.\n", model.TechName[tech], old, level))
		sp.TechLevel[tech] = level
	}
}

// newHighTechItems logs what the species can now build, having raised a
// technology from level from to level to.
func (f *finishPhase) newHighTechItems(tech, from, to int) {
	for i := range model.MaxItems {
		req := model.ItemTechRequirement[i]
		if model.ItemCriticalTech[i] == tech && to >= req && from < req {
			f.str("  You now have the technology to build " + model.ItemName[i] + "s.\n")
		}
	}
	if tech == model.MA && from < 25 && to >= 25 {
		f.str("  You now have the technology to do interspecies construction.\n")
	}
}

// receiveKnowledge raises the species' knowledge of the technologies other
// species taught it.
func (f *finishPhase) receiveKnowledge() {
	sp := f.sp
	for _, t := range f.tr {
		if t.Type != model.KnowledgeTransfer || t.Recipient != sp.ID {
			continue
		}
		tech := t.Value
		if t.Number3 <= max(sp.TechLevel[tech], sp.TechKnowledge[tech]) {
			continue
		}
		sp.TechKnowledge[tech] = t.Number3
		f.event()
		f.str(fmt.Sprintf("  SP %s transferred knowledge of %s to you up to tech level %d.\n",
			t.Name1, model.TechName[tech], t.Number3))
	}
}

// finishColony ends the turn for one colony: it installs units, takes in an
// assimilated colony, sets the population available next turn, applies
// attrition and the home planet's automatic growth, and adds the colony's
// economic base to its planet's total.
func (f *finishPhase) finishColony(np *model.Nampla, home *model.Planet) {
	sp, cp := f.sp, np.Planet
	np.UseOnAmbush = 0
	np.Hidden, np.Hiding = np.Hiding, 0
	np.MiBase += np.IUsToInstall
	np.MaBase += np.AUsToInstall
	np.IUsToInstall, np.AUsToInstall = 0, 0
	f.assimilate(np)

	np.PopUnits = 0
	eb := np.MiBase + np.MaBase
	total := eb + np.ItemQuantity[model.CU] + np.ItemQuantity[model.PD]
	switch {
	case np.Status&model.HomePlanet != 0:
		if np.Status&model.Populated != 0 {
			np.PopUnits = hpAvailablePop
			if sp.HpOriginalBase != 0 {
				// The home planet was bombed; it recovers once its base is
				// back.
				if eb >= sp.HpOriginalBase {
					sp.HpOriginalBase = 0
				} else {
					np.PopUnits = (eb * hpAvailablePop) / sp.HpOriginalBase
				}
			}
		}
	case np.Status&model.Populated != 0:
		f.growColony(np, home, cp, total)
	}

	if np.Status&model.Populated != 0 {
		f.attrition(np)
	}

	if np.Status&model.HomePlanet != 0 {
		// An automatic 2% increase, split between mining and manufacturing.
		ib, ab := np.MiBase, np.MaBase
		increment := (20 * (ib + ab)) / 1000
		md := cp.MiningDifficulty
		denom := 100 + md
		abInc := (100*(increment+ib) - md*ab + denom/2) / denom
		ibInc := increment - abInc
		if ibInc < 0 {
			abInc, ibInc = increment, 0
		}
		if abInc < 0 {
			ibInc, abInc = increment, 0
		}
		np.MiBase += ibInc
		np.MaBase += abInc
	}

	checkPopulation(np)
	if np.Status&model.HomePlanet == 0 {
		f.econBase[cp] += np.MiBase + np.MaBase
	}
}

// assimilate adds to the colony the base and shipyards of the colonies on
// its planet that the species assimilated this turn.
func (f *finishPhase) assimilate(np *model.Nampla) {
	for _, t := range f.tr {
		if t.Type != model.Assimilation || t.Value != f.sp.ID ||
			t.X != np.X || t.Y != np.Y || t.Z != np.Z || t.PN != np.PN {
			continue
		}
		ib, ab, ns := t.Number1, t.Number2, t.Number3
		np.MiBase += ib
		np.MaBase += ab
		np.Shipyards += ns
		f.event()
		f.str(fmt.Sprintf("  Assimilation of %s PL %s increased mining base of %s PL %s by %d.%d, and manufacturing base by %d.%d",
			t.Name1, t.Name2, f.sp.Name, np.Name, ib/10, ib%10, ab/10, ab%10))
		if ns > 0 {
			f.str(fmt.Sprintf(". Number of shipyards was also increased by %d", ns))
		}
		f.str(".\n")
	}
}

// growColony sets the population a colony makes available next turn, which
// grows with the species' life support margin, and wipes out a colony its
// life support can no longer keep alive. Mining and resort colonies do not
// grow, nor does a colony of only planetary defenses.
func (f *finishPhase) growColony(np *model.Nampla, home, cp *model.Planet, total int) {
	sp := f.sp
	lsNeeded := lifeSupportNeeded(sp, home, cp)
	pct := 10 * (100 - (100*lsNeeded)/sp.TechLevel[model.LS])
	if pct < 0 {
		f.event()
		f.str("  !!! Life support tech level was too low to support colony on PL " + np.Name + ". Colony was destroyed.\n")
		np.Status = model.Colony
		np.MiBase, np.MaBase, np.PopUnits = 0, 0, 0
		np.ItemQuantity[model.PD], np.ItemQuantity[model.CU] = 0, 0
		np.SiegeEff = 0
		return
	}
	pct /= 100
	// Two draws, which may be of 0: a variation centered on zero.
	pct += f.rndC(pct/4) - f.rndC(pct/4)
	pct += sp.TechLevel[model.BI] / 20
	change := (pct * total) / 100

	if np.MiBase > 0 && np.MaBase == 0 {
		np.Status |= model.MiningColony
		change = 0
	} else if np.Status&model.MiningColony != 0 {
		np.Status &^= model.MiningColony
		change = 0
	}
	if np.MaBase > 0 && np.MiBase == 0 && lsNeeded <= 6 && cp.Gravity <= home.Gravity {
		np.Status |= model.ResortColony
		change = 0
	} else if np.Status&model.ResortColony != 0 {
		np.Status &^= model.ResortColony
		change = 0
	}
	if total == np.ItemQuantity[model.PD] {
		// Probably an invasion force.
		change = 0
	}
	np.PopUnits = change
}

// attrition takes one unit from a populated colony of fewer than 50 units in
// all: from its available population if it has any, silently, or else from
// its colonists, its defenses, its manufacturing base or its mining base.
func (f *finishPhase) attrition(np *model.Nampla) {
	total := np.PopUnits + np.MiBase + np.MaBase + np.ItemQuantity[model.CU] + np.ItemQuantity[model.PD]
	if total <= 0 || total >= 50 {
		return
	}
	if np.PopUnits > 0 {
		np.PopUnits--
		return
	}
	f.event()
	switch {
	case np.ItemQuantity[model.CU] > 0:
		np.ItemQuantity[model.CU]--
		f.str("  Number of colonist units on PL " + np.Name + " was reduced by one unit due to normal attrition.")
	case np.ItemQuantity[model.PD] > 0:
		np.ItemQuantity[model.PD]--
		f.str("  Number of planetary defense units on PL " + np.Name + " was reduced by one unit due to normal attrition.")
	case np.MaBase > 0:
		np.MaBase--
		f.str("  Manufacturing base of PL " + np.Name + " was reduced by 0.1 due to normal attrition.")
	default:
		np.MiBase--
		f.str("  Mining base of PL " + np.Name + " was reduced by 0.1 due to normal attrition.")
	}
	if total == 1 {
		f.str(" The colony is dead!")
	}
	f.str("\n")
}

// logLandingRequests logs the aliens that asked to land on the species'
// colonies, and whether they were let in.
func (f *finishPhase) logLandingRequests() {
	for _, t := range f.tr {
		if t.Type != model.LandingRequest || t.Number1 != f.sp.ID {
			continue
		}
		f.event()
		granted := " was denied"
		if t.Value != 0 {
			granted = " was granted"
		}
		f.str("  " + t.Name2 + " owned by SP " + t.Name3 + granted + " permission to land on PL " + t.Name1 + ".\n")
	}
}

// logConstruction logs what other species built for this one.
func (f *finishPhase) logConstruction() {
	for _, t := range f.tr {
		if t.Type != model.InterspeciesConstruction || t.Recipient != f.sp.ID {
			continue
		}
		f.event()
		if t.Value == 1 {
			were := "s were"
			if t.Number1 == 1 {
				were = " was"
			}
			f.str(fmt.Sprintf("  %d %s%s constructed for you by SP %s on PL %s.\n",
				t.Number1, model.ItemName[t.Number2], were, t.Name1, t.Name2))
		} else {
			f.str("  " + t.Name2 + " was constructed for you by SP " + t.Name1 + ".\n")
		}
	}
}

// logSiegeDetections logs what the species' besieging forces detected and
// destroyed.
func (f *finishPhase) logSiegeDetections() {
	for _, t := range f.tr {
		if t.Type != model.DetectionDuringSiege || t.Number3 != f.sp.ID {
			continue
		}
		f.event()
		f.str("  During the siege of " + t.Name3 + " PL " + t.Name1 + ", your forces detected the ")
		switch t.Value {
		case 1:
			f.str("landing of " + t.Name2 + " on the planet.\n")
		case 2:
			f.str("construction of " + t.Name2 + ", but you destroyed it before it could be completed.\n")
		case 3:
			f.str("construction of planetary defenses, but you destroyed them before they could be completed.\n")
		case 4, 5:
			s := ""
			if t.Number1 > 1 {
				s = "s"
			}
			dir := " to PL "
			if t.Value == 5 {
				dir = " from PL "
			}
			f.str(fmt.Sprintf("transfer of %d %s%s%s%s, but you destroyed them in transit.\n",
				t.Number1, model.ItemName[t.Number2], s, dir, t.Name2))
		default:
			panic(fmt.Sprintf("finish: siege detection of unknown kind %d", t.Value))
		}
	}
}

// deliverMessages records the messages other species sent this one and
// logs them from the records, so the log and the events cannot disagree.
func (f *finishPhase) deliverMessages() {
	for _, t := range f.tr {
		if t.Type != model.MessageToSpecies || t.Number2 != f.sp.ID {
			continue
		}
		// The C engine skips a message whose file is missing: its text is
		// then empty.
		m := f.w.RecordMessageReceived(model.MessageReceived{
			SpeciesID: f.sp.ID, Turn: f.w.Galaxy.TurnNumber,
			SenderID: t.Number1, SenderName: t.Name1, Text: f.w.Messages[t.Value],
		})
		f.event()
		f.str("\n  You received the following message from SP " + m.SenderName + ":\n\n")
		f.direct(m.Text)
		f.str("\n  *** End of Message ***\n\n")
	}
}

// updateContacts adds to the species' contacts every alien in a system
// where it has a colony or ship, unless the alien is hidden from it. It runs
// after the turn number has advanced, so that number is the turn's.
func (f *finishPhase) updateContacts(sp *model.Species) {
	locs := f.w.Locations
	for _, a := range locs {
		if a.S != sp.ID {
			continue
		}
		for _, b := range locs {
			if b.S == sp.ID || b.X != a.X || b.Y != a.Y || b.Z != a.Z {
				continue
			}
			if alienIsVisible(f.w, b.X, b.Y, b.Z, sp, f.w.SpeciesByNumber(b.S)) {
				f.w.RecordContact(sp, b.S, f.w.Galaxy.TurnNumber, model.ContactSector)
			}
		}
	}
}

// alienIsVisible reports whether sp can see alien at x y z: alien has a ship
// there in orbit or deep space that is not field-distorted, or a populated
// colony that is not hidden or shares its planet with one of sp's.
// fhc: alien_is_visible.
func alienIsVisible(w *model.World, x, y, z int, sp, alien *model.Species) bool {
	for _, sh := range alien.Ships {
		if sh.X == x && sh.Y == y && sh.Z == z && sh.ItemQuantity[model.FD] != sh.Tonnage &&
			(sh.Status == model.InOrbit || sh.Status == model.InDeepSpace) {
			return true
		}
	}
	for _, an := range alien.Namplas {
		if an.X != x || an.Y != y || an.Z != z || an.Status&model.Populated == 0 {
			continue
		}
		if an.Hidden == 0 {
			return true
		}
		for _, np := range sp.Namplas {
			if np.X == x && np.Y == y && np.Z == z && np.PN == an.PN && np.Status&model.Populated != 0 {
				return true
			}
		}
	}
	return false
}

// fleetCost returns the species' fleet maintenance cost and that cost in
// hundredths of a percent of its total production.
func fleetCost(sp *model.Species) (cost, percent int) {
	for _, sh := range sp.Ships {
		if sh.PN == 99 {
			continue
		}
		n := 20 * sh.Tonnage
		switch sh.Class {
		case model.TR:
			n = 4 * sh.Tonnage
		case model.BA:
			n = 10 * sh.Tonnage
		}
		if sh.ShipType == model.SubLight {
			n -= (25 * n) / 100
		}
		cost += n
	}
	// The military discount.
	cost -= ((sp.TechLevel[model.ML] / 2) * cost) / 100

	production := 0
	home := sp.HomePlanet()
	for _, np := range sp.Namplas {
		if np.PN == 99 || np.Status&model.DisbandedColony != 0 {
			continue
		}
		cp := np.Planet
		penalty := 0
		if ls := lifeSupportNeeded(sp, home, cp); ls != 0 {
			penalty = (100 * ls) / sp.TechLevel[model.LS]
		}
		rms := (10 * sp.TechLevel[model.MI] * np.MiBase) / cp.MiningDifficulty
		rms -= (penalty * rms) / 100
		capacity := (sp.TechLevel[model.MA] * np.MaBase) / 10
		capacity -= (penalty * capacity) / 100
		var balance int
		switch {
		case np.Status&model.MiningColony != 0:
			balance = (2 * rms) / 3
		case np.Status&model.ResortColony != 0:
			balance = (2 * capacity) / 3
		default:
			balance = min(rms+np.ItemQuantity[model.RM], capacity)
		}
		production += ((cp.EconEfficiency * balance) + 50) / 100
	}
	if production > 0 {
		return cost, (10000 * cost) / production
	}
	return cost, 10000
}
