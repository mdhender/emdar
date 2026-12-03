package engine

import (
	"bytes"
	"fmt"
	"strconv"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// Battle resolution: how one battle is fought once every species in the
// sector is known.
// fhc: do_battle and do_ambush in internal/game/combat1.go, and
// internal/game/combat2.go.

// The kinds of unit in an action. A unit attacked in a bombardment, germ
// warfare or siege is marked with the last two.
const (
	unitShip = iota + 1
	unitNampla
	unitGenocide // a target of bombardment or germ warfare
	unitBesieged // a target of a siege
)

// The strategic targets of a TARGET order.
const (
	targetWarships = iota + 1
	targetTransports
	targetStarbases
	targetPDs
)

// unit is a ship or colony taking part in one action of a battle.
type unit struct {
	sp    int // index of its species in the battle
	utype int
	// ship is set for a ship, nampla for a colony. A ship keeps its ship
	// when it is marked unitGenocide or unitBesieged.
	ship             *model.Ship
	nampla           *model.Nampla
	numShots         int
	shotsLeft        int
	weaponDamage     int
	shieldStrength   int
	shieldLeft       int
	originalAgeOrPDs int
	bombDamage       int
	surprised        bool
}

// action is the units taking part in one action of a battle (a deep-space
// fight, or an attack on one planet) and the military levels that limit a
// deep-space defense.
type action struct {
	units                    []*unit
	attackingML, defendingML int
	deepSpaceDefense         bool
}

// combatOption is one action a battle may have: an attack option and the
// planet it is fought at (0 for deep space).
type combatOption struct {
	option orders.EngageOption
	where  int
}

// consolidate adds an attack option to the list, after the planet attack
// that bombardment, germ warfare and siege need first, unless it is there
// already. Defensive options are not actions and are left out.
func consolidate(list []combatOption, option orders.EngageOption, where int) []combatOption {
	if option < orders.DeepSpaceFight {
		return list
	}
	if option > orders.PlanetAttack {
		list = consolidate(list, orders.PlanetAttack, where)
	}
	for _, o := range list {
		if o.option == option && o.where == where {
			return list
		}
	}
	return append(list, combatOption{option, where})
}

// label is how a species is named in the battle log: by its distorted
// number if all its units there are field-distorted, otherwise by name.
func (c *combatPhase) label(cb *combatant) string {
	if cb.fieldDistorted {
		return strconv.Itoa(distortedNumber(c.w, cb.sp.ID))
	}
	return cb.sp.Name
}

// at reports whether x, y, z is the battle sector.
func (b *battle) at(x, y, z int) bool { return x == b.x && y == b.y && z == b.z }

// fight fights one battle, logs it to every species in it, and removes the
// ships it destroyed.
func (c *combatPhase) fight(b *battle) error {
	n := len(b.who)
	combatBuf, summaryBuf := &bytes.Buffer{}, &bytes.Buffer{}
	c.log.file, c.log.summary = combatBuf, summaryBuf
	c.log.toSummary = true

	for _, cb := range b.who {
		c.modified[cb.sp.ID] = true
		identifiable, unidentifiable := 0, 0
		for _, np := range cb.sp.Namplas {
			if b.at(np.X, np.Y, np.Z) && np.Status&model.Populated != 0 {
				identifiable++
			}
		}
		for _, sh := range cb.sp.Ships {
			if !b.at(sh.X, sh.Y, sh.Z) {
				continue
			}
			switch sh.Status {
			case model.UnderConstruction, model.JumpedInCombat, model.ForcedJump:
				continue
			}
			sh.DestX = 0   // not yet exposed
			sh.DestY = 100 // shields at 100%
			if sh.ItemQuantity[model.FD] == sh.Tonnage {
				unidentifiable++
			} else {
				identifiable++
			}
		}
		cb.fieldDistorted = identifiable == 0 && unidentifiable > 0
	}

	if c.strike {
		c.log.str("\nStrike log:\n")
	} else {
		c.log.str("\nCombat log:\n")
	}
	c.log.str(fmt.Sprintf("\n  Battle orders were received for sector %d, %d, %d. The following species are present:\n\n", b.x, b.y, b.z))

	// enemy[i][j] is 1 if species i attacks species j, 2 if it hijacks it.
	b.enemy = square(n)
	b.xAttackedY = make([][]bool, n)
	b.germBombsUsed = square(n)
	for i, cb := range b.who {
		b.xAttackedY[i] = make([]bool, n)
		for _, e := range cb.enemies {
			if e == 0 {
				break
			}
			v := 1
			if e < 0 {
				e, v = -e, 2
			}
			for j, other := range b.who {
				if other.sp.ID == e {
					b.enemy[i][j] = v
				}
			}
		}
	}

	// A species can be surprised only if it gave no battle orders and only
	// allies attack it. Attacking an ally is a betrayal.
	for si, cb := range b.who {
		for i := 0; i < n; i++ {
			if i == si || b.enemy[si][i] == 0 {
				continue
			}
			if cb.fieldDistorted {
				b.who[i].canBeSurprised = 0
				continue
			}
			betrayal := model.ContactBit(b.who[i].sp.Ally, cb.sp.ID-1)
			if betrayal {
				traitor, betrayed := cb.sp.ID, b.who[i].sp.ID
				c.makeEnemy[betrayed-1][traitor-1] = betrayed
				c.autoEnemy(traitor, betrayed)
			}
			if b.who[i].canBeSurprised != 0 && !betrayal {
				b.who[i].canBeSurprised = 0
			}
		}
	}

	// Whoever attacks a species also fights the species allied with it.
	for si := range b.who {
		for i := 0; i < n; i++ {
			if i == si || b.enemy[si][i] == 0 {
				continue
			}
			j := b.who[i].sp.ID - 1
			for k := 0; k < n; k++ {
				if k == si || k == i || !model.ContactBit(b.who[k].sp.Ally, j) {
					continue
				}
				if b.enemy[si][k] == 0 {
					b.enemy[si][k] = 1
				}
				if b.enemy[k][si] == 0 {
					b.enemy[k][si] = 1
				}
			}
		}
	}

	// A species with no battle orders that no one attacks is marked 55.
	for si, cb := range b.who {
		if cb.canBeSurprised == 0 {
			continue
		}
		cb.canBeSurprised = 55
		for i := 0; i < n; i++ {
			if i != si && b.enemy[i][si] != 0 {
				cb.canBeSurprised = 1
				break
			}
		}
	}

	for _, cb := range b.who {
		if cb.canBeSurprised != 0 {
			c.log.str("    SP " + c.label(cb) + " does not appear to be ready for combat.\n")
		} else {
			c.log.str("    SP " + c.label(cb) + " is mobilized and ready for combat.\n")
		}
	}

	// Ambushes: once for every species the ambusher attacks.
	for i, cb := range b.who {
		cb.ambushAmount = 0
		for _, np := range cb.sp.Namplas {
			if b.at(np.X, np.Y, np.Z) {
				cb.ambushAmount += np.UseOnAmbush
			}
		}
		if cb.ambushAmount == 0 {
			continue
		}
		for j := 0; j < n; j++ {
			if b.enemy[i][j] != 0 {
				c.ambush(i, b)
			}
		}
	}

	// Enmity is mutual.
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if b.enemy[i][j] != 0 && b.enemy[j][i] == 0 {
				b.enemy[j][i] = 1
			}
		}
	}

	// The actions, in order. A deep-space defense makes the deep-space
	// fight come first.
	var opts []combatOption
deepSpace:
	for _, cb := range b.who {
		for _, e := range cb.engage {
			if e.option == orders.DeepSpaceDefense {
				opts = consolidate(opts, orders.DeepSpaceFight, 0)
				break deepSpace
			}
		}
	}
	for _, cb := range b.who {
		for _, e := range cb.engage {
			opts = consolidate(opts, e.option, e.planet)
		}
	}

	// Ships with unconditional withdraw orders escape before the first
	// round of a later action.
	withdrawFirst, battleHere, firstAction := false, false, true
	for _, co := range opts {
		option, where := co.option, co.where
		act, fights := c.fightingParams(option, where, b)
		if !fights {
			continue
		}
		if !battleHere {
			for _, cb := range b.who {
				if cb.canBeSurprised != 0 && cb.canBeSurprised != 55 {
					c.log.str("\n    SP " + c.label(cb) + " is taken by surprise!\n")
				}
			}
		}
		battleHere = true
		for _, cb := range b.who {
			cb.canBeSurprised = 0
		}

		maxRounds := 10000
		switch {
		case option == orders.DeepSpaceFight && act.attackingML > 0 && act.defendingML > 0 && act.deepSpaceDefense:
			// The defender keeps the fight in deep space as long as it can.
			maxRounds = max(act.defendingML-act.attackingML, 1)
		case option == orders.PlanetBombardment:
			// The damage of ten simulated rounds.
			maxRounds = 10
		case option == orders.GermWarfare || option == orders.Siege:
			// Only who attacks whom matters.
			maxRounds = 1
		}

		listUnits := true
		switch {
		case where == 0:
			c.log.str("\n    The battle begins in deep space, outside the range of planetary defenses...\n")
		case option == orders.PlanetAttack:
			verb := "moves"
			if firstAction {
				verb = "begins"
			}
			c.log.str(fmt.Sprintf("\n    The battle %s within range of planet #%d...\n", verb, where))
		case option == orders.PlanetBombardment:
			c.log.str(fmt.Sprintf("\n    Bombardment of planet #%d begins...\n", where))
		case option == orders.GermWarfare:
			c.log.str(fmt.Sprintf("\n    Germ warfare commences against planet #%d...\n", where))
		case option == orders.Siege:
			c.log.str(fmt.Sprintf("\n    Siege of planet #%d is now in effect...\n\n", where))
			listUnits = false
		}
		if listUnits {
			c.listUnits(option, where, b, act)
		}

		c.truncate = true
		round := 1
		c.log.toSummary = false // rounds log only the important events to the summary
		if option >= orders.PlanetBombardment {
			c.log.disabled = true // the rounds are a simulation
		}
		for round <= maxRounds {
			if withdrawFirst {
				c.withdrawalCheck(b, act)
			}
			if !c.round(option, round, b, act) {
				break
			}
			if !withdrawFirst {
				c.withdrawalCheck(b, act)
			}
			withdrawFirst = true
			regenerateShields(b, act)
			round++
		}
		c.log.toSummary = true
		c.log.disabled = false

		if round == 1 {
			c.log.str("      ...But it seems that the attackers had nothing to attack!\n")
			continue
		}

		switch option {
		case orders.PlanetBombardment, orders.GermWarfare:
			for _, u := range act.units {
				if u.utype != unitGenocide {
					continue
				}
				if u.nampla == nil {
					// fhc dereferences a nil colony here.
					return fmt.Errorf("combat: ship %q attacked in a bombardment or germ warfare at %d %d %d is not a colony", u.ship.Name, b.x, b.y, b.z)
				}
				for i := 0; i < n; i++ {
					if !b.xAttackedY[i][u.sp] {
						continue
					}
					c.log.str("      SP " + c.label(b.who[i]) + " bombards SP " + b.who[u.sp].sp.Name + " on PL " + u.nampla.Name + ".\n")
					if option == orders.GermWarfare {
						c.germWarfare(i, u, b)
					}
				}
				if option == orders.PlanetBombardment {
					c.bombardment(u, b)
				}
			}
		case orders.Siege:
			if err := c.siege(b, act); err != nil {
				return err
			}
		}
		c.truncate = false
		firstAction = false
	}

	if !battleHere {
		if n == 1 {
			c.log.str("    But there was no one to fight with!\n")
		} else if !b.ambushTookPlace {
			c.log.str("    But no one was willing to throw the first punch!\n")
		}
	}
	c.log.both(fmt.Sprintf("\n  End of battle in sector %d, %d, %d.\n", b.x, b.y, b.z))
	c.log.file, c.log.summary = nil, nil

	for _, cb := range b.who {
		src := combatBuf
		if cb.summaryOnly {
			src = summaryBuf
		}
		c.tempLog(cb.sp.ID).Write(readlnCopy(src.Bytes()))
		for _, sh := range cb.sp.Ships {
			if sh.Age < 50 || sh.PN == 99 || !b.at(sh.X, sh.Y, sh.Z) || sh.Status == model.UnderConstruction {
				continue
			}
			deleteShip(sh)
		}
	}
	return nil
}

// square returns an n by n matrix of zeros.
func square(n int) [][]int {
	m := make([][]int, n)
	for i := range m {
		m[i] = make([]int, n)
	}
	return m
}

// deleteShip marks a ship's record unused.
func deleteShip(sh *model.Ship) {
	*sh = model.Ship{PN: 99, Name: "Unused"}
}

// listUnits logs the units taking part in an action, each ship named as if
// it were already where the action is fought.
func (c *combatPhase) listUnits(option orders.EngageOption, where int, b *battle, act *action) {
	c.truncate = false
	c.log.str("\n      Units present:")
	current, needComma := -1, false
	for _, u := range act.units {
		if u.sp != current {
			current, needComma = u.sp, false
			c.log.str("\n        SP " + c.label(b.who[current]) + ": ")
		}
		if u.utype == unitShip {
			sh := u.ship
			status, pn := sh.Status, sh.PN
			if option == orders.DeepSpaceFight {
				sh.Status, sh.PN = model.InDeepSpace, 0
			} else {
				sh.Status, sh.PN = model.InOrbit, where
			}
			if sh.Special != nonCombatant {
				if needComma {
					c.log.str(", ")
				}
				c.log.str(shipName(sh, c.truncate, !b.who[current].fieldDistorted))
				needComma = true
			}
			sh.Status, sh.PN = status, pn
			continue
		}
		if needComma {
			c.log.str(", ")
		}
		c.log.str("PL " + u.nampla.Name)
		needComma = true
	}
	c.log.str("\n\n")
}

// ambush ages the ships of every species the ambushing species attacks.
func (c *combatPhase) ambush(ai int, b *battle) {
	amb := b.who[ai]
	friendly := 0
	for _, sh := range amb.sp.Ships {
		if sh.PN != 99 && b.at(sh.X, sh.Y, sh.Z) && sh.Class != model.TR && sh.Class != model.BA {
			friendly += sh.Tonnage
		}
	}
	enemy := 0
	for a, cb := range b.who {
		if b.enemy[ai][a] == 0 {
			continue
		}
		for _, sh := range cb.sp.Ships {
			if sh.PN == 99 || !b.at(sh.X, sh.Y, sh.Z) {
				continue
			}
			if sh.Class == model.TR {
				enemy += sh.Tonnage
			} else {
				enemy += 10 * sh.Tonnage
			}
		}
	}
	if enemy == 0 {
		return
	}
	inc := (10 * amb.ambushAmount) / enemy
	inc = (friendly * inc) / enemy
	b.ambushTookPlace = true
	if inc < 1 {
		c.log.str("\n    SP " + amb.sp.Name + " attempted an ambush, but the ambush was completely ineffective!\n")
		return
	}
	for a, cb := range b.who {
		if b.enemy[ai][a] == 0 {
			continue
		}
		c.log.str("\n    SP " + c.label(cb) + " was ambushed by SP " + amb.sp.Name + "!\n")
		for _, sh := range cb.sp.Ships {
			if sh.PN == 99 || !b.at(sh.X, sh.Y, sh.Z) {
				continue
			}
			sh.Age += inc
			if sh.ArrivedViaWormhole != 0 {
				sh.Age += inc
			}
			if sh.Age <= 49 {
				continue
			}
			s := "      " + shipName(sh, true, false)
			if cb.fieldDistorted {
				fd := sh.ItemQuantity[model.FD]
				sh.ItemQuantity[model.FD] = 0
				s += " = " + cb.sp.Name + " " + shipName(sh, true, false)
				sh.ItemQuantity[model.FD] = fd
			}
			s += cargoList(sh)
			c.log.str(s + " was destroyed in the ambush!\n")
		}
	}
}

// cargoList returns " (cargo: 5 RM,2 PD)" for a ship's cargo, or "".
func cargoList(sh *model.Ship) string {
	s := ""
	for i, q := range sh.ItemQuantity {
		if q <= 0 {
			continue
		}
		if s == "" {
			s = " (cargo: "
		} else {
			s += ","
		}
		s += fmt.Sprintf("%d %s", q, model.ItemAbbr[i])
	}
	if s != "" {
		s += ")"
	}
	return s
}

// disbandedShip reports whether a ship is on the surface of a disbanded
// colony, or is a starbase orbiting one.
func disbandedShip(sp *model.Species, sh *model.Ship) bool {
	for _, np := range sp.Namplas {
		if np.X != sh.X || np.Y != sh.Y || np.Z != sh.Z || np.PN != sh.PN || np.Status&model.DisbandedColony == 0 {
			continue
		}
		if sh.ShipType != model.Starbase && sh.Status == model.InOrbit {
			continue
		}
		return true
	}
	return false
}

// shipPower is 100 times a ship's tonnage to the power 1.2, by tonnage.
var shipPower = [101]int{
	0,
	100, 230, 374, 528, 690, 859, 1033, 1213, 1397, 1585,
	1777, 1973, 2171, 2373, 2578, 2786, 2996, 3209, 3424, 3641,
	3861, 4082, 4306, 4532, 4759, 4988, 5220, 5452, 5687, 5923,
	6161, 6400, 6641, 6883, 7127, 7372, 7618, 7866, 8115, 8365,
	8617, 8870, 9124, 9379, 9635, 9893, 10151, 10411, 10672, 10934,
	11197, 11461, 11725, 11991, 12258, 12526, 12795, 13065, 13336, 13608,
	13880, 14154, 14428, 14703, 14979, 15256, 15534, 15813, 16092, 16373,
	16654, 16936, 17218, 17502, 17786, 18071, 18356, 18643, 18930, 19218,
	19507, 19796, 20086, 20377, 20668, 20960, 21253, 21547, 21841, 22136,
	22431, 22727, 23024, 23321, 23619, 23918, 24217, 24517, 24818, 25119,
}

// power returns the combat power of a unit of the given tonnage. Above 100
// tons it is about 1.149 times the power of the two halves.
// fhc: power in internal/game/ship.go.
func power(tonnage int) int {
	if tonnage <= 100 {
		return shipPower[tonnage]
	}
	t1 := tonnage / 2
	return 1149 * (power(t1) + power(tonnage-t1)) / 1000
}

// fightingParams collects the units that take part in an action and their
// shots, weapons and shields. It reports false if no fight takes place:
// the right attackers and defenders are not there, or none are enemies.
// Shields start full, less the damage a ship took in an earlier action.
func (c *combatPhase) fightingParams(option orders.EngageOption, location int, b *battle) (*action, bool) {
	act := &action{}
	var attackingShips, defendingShips, attackingPDs bool
	for si, cb := range b.who {
		ml := cb.sp.TechLevel[model.ML]
		for _, sh := range cb.sp.Ships {
			if !b.at(sh.X, sh.Y, sh.Z) || sh.PN == 99 || sh.Age > 49 {
				continue
			}
			switch sh.Status {
			case model.UnderConstruction, model.ForcedJump, model.JumpedInCombat:
				continue
			}
			if sh.Class == model.TR && sh.PN != location && option != orders.GermWarfare {
				continue
			}
			if disbandedShip(cb.sp, sh) {
				continue
			}
			if (option == orders.Siege || option == orders.PlanetBombardment) && sh.Special == nonCombatant {
				continue
			}
			use := false
			for _, e := range cb.engage {
				switch e.option {
				case orders.DefenseInPlace:
					if sh.PN != location {
						break
					}
					defendingShips, use = true, true
				case orders.DeepSpaceDefense:
					if option != orders.DeepSpaceFight || (sh.Class == model.BA && sh.PN != 0) {
						break
					}
					defendingShips, use, act.deepSpaceDefense = true, true, true
					act.defendingML = max(act.defendingML, ml)
				case orders.PlanetDefense:
					if location != e.planet || (sh.Class == model.BA && sh.PN != location) {
						break
					}
					defendingShips, use = true, true
				case orders.DeepSpaceFight:
					if option != orders.DeepSpaceFight || (sh.Class == model.BA && sh.PN != 0) {
						break
					}
					act.defendingML = max(act.defendingML, ml)
					defendingShips, attackingShips, use = true, true, true
				default: // planet attack, bombardment, germ warfare, siege
					if sh.Class == model.BA && sh.PN != location {
						break
					}
					if sh.Class == model.TR && option == orders.Siege {
						break
					}
					if option == orders.DeepSpaceFight && !c.hasColonyAt(cb.sp, b) {
						// Outsiders attacking a planet fight in deep space
						// first; locals attacking locals do not.
						attackingShips, use = true, true
						act.attackingML = max(act.attackingML, ml)
						break
					}
					if (option != e.option && option != orders.PlanetAttack) || location != e.planet {
						break
					}
					attackingShips, use = true, true
				}
			}
			if use {
				act.units = append(act.units, &unit{sp: si, utype: unitShip, ship: sh, originalAgeOrPDs: sh.Age})
			}
		}

		for _, np := range cb.sp.Namplas {
			if !b.at(np.X, np.Y, np.Z) || np.PN != location || np.Status&model.Populated == 0 || np.Status&model.DisbandedColony != 0 {
				continue
			}
			for _, e := range cb.engage {
				if e.planet != location || e.option < orders.PlanetAttack {
					continue
				}
				if option != e.option && option != orders.PlanetAttack {
					continue
				}
				if np.ItemQuantity[model.PD] > 0 {
					attackingPDs = true
				}
			}
			act.units = append(act.units, &unit{sp: si, utype: unitNampla, nampla: np, originalAgeOrPDs: np.ItemQuantity[model.PD]})
		}
	}

	switch option {
	case orders.DeepSpaceFight:
		if !attackingShips || !defendingShips {
			return act, false
		}
	case orders.PlanetAttack, orders.PlanetBombardment:
		if !attackingShips && !attackingPDs {
			return act, false
		}
	default: // siege, germ warfare
		if !attackingShips {
			return act, false
		}
	}

	enemies := false
	for _, u := range act.units {
		for _, v := range act.units {
			if b.enemy[u.sp][v.sp] != 0 {
				enemies = true
			}
		}
	}
	if !enemies {
		return act, false
	}

	for _, u := range act.units {
		cb := b.who[u.sp]
		var tons int
		if u.utype == unitShip {
			tons = u.ship.Tonnage
		} else {
			pd := u.nampla.ItemQuantity[model.PD]
			tons = pd / 200
			if tons < 1 && pd > 0 {
				tons = 1
			}
		}
		offense, defense := power(tons), power(tons)
		if u.utype == unitShip {
			sh := u.ship
			if sh.Class == model.TR {
				// Transports are not designed for combat.
				offense /= 10
				defense /= 10
			} else if sh.Class != model.BA {
				// Auxiliary shield generators and gun units.
				for i, t := model.SG1, 5; i <= model.SG9; i, t = i+1, t+5 {
					if sh.ItemQuantity[i] > 0 {
						defense += sh.ItemQuantity[i] * power(t)
					}
				}
				for i, t := model.GU1, 5; i <= model.GU9; i, t = i+1, t+5 {
					if sh.ItemQuantity[i] > 0 {
						offense += sh.ItemQuantity[i] * power(t)
					}
				}
			}
			offense -= (sh.Age * offense) / 50
			defense -= (sh.Age * defense) / 50
		}
		ml, ls := cb.sp.TechLevel[model.ML], cb.sp.TechLevel[model.LS]
		offense += (ml * offense) / 50
		defense += (ls * defense) / 50
		if cb.hijacker && (option == orders.DeepSpaceFight || option == orders.PlanetAttack) {
			offense /= 4
			defense /= 4
		}

		shots := min(offense/1500+1, 5)
		if ml == 0 || offense == 0 {
			shots = 0
		}
		u.numShots, u.shotsLeft = shots, shots
		if shots > 0 {
			u.weaponDamage = (2 * offense) / shots
		}
		u.shieldStrength = defense
		if u.utype == unitShip {
			// DestY holds the percentage of shields left after the last
			// action.
			defense = (u.ship.DestY * defense) / 100
		}
		u.shieldLeft = defense
		u.surprised = cb.canBeSurprised != 0
	}
	return act, true
}

// hasColonyAt reports whether the species has a populated colony in the
// battle sector.
func (c *combatPhase) hasColonyAt(sp *model.Species, b *battle) bool {
	for _, np := range sp.Namplas {
		if b.at(np.X, np.Y, np.Z) && np.Status&model.Populated != 0 {
			return true
		}
	}
	return false
}

// liveShots returns the shots a unit fires this round: none if it is
// surprised or a hiding ship.
func (u *unit) liveShots() int {
	if u.surprised || (u.utype == unitShip && u.ship.Special == nonCombatant) {
		return 0
	}
	return u.numShots
}

// round fights one round of an action, and reports whether anyone fired.
func (c *combatPhase) round(option orders.EngageOption, roundNumber int, b *battle, act *action) bool {
	for i := range b.who {
		for j := range b.who {
			b.xAttackedY[i][j] = false
			b.germBombsUsed[i][j] = 0
		}
	}
	units := act.units

	// A species with only hiding ships left fights with them. As in fhc,
	// every unit not of the first unit's species starts a new group.
	start, total, first := 0, 0, units[0].sp
	for ui, u := range units {
		if u.sp != first {
			if total == 0 {
				for _, v := range units[start:ui] {
					if v.utype == unitShip {
						v.ship.Special = 0
					}
				}
			}
			start, total = ui, 0
		}
		total += u.liveShots()
	}

	total = 0
	for _, u := range units {
		u.shotsLeft = u.liveShots()
		total += u.shotsLeft
	}

	headerPrinted, occurred := false, false
	for total > 0 {
		// Units that are gone fire no more. A colony is read as fhc reads
		// it through the C engine's ship-shaped cast: its age is its GU9
		// count and its special its item 36.
		for _, u := range units {
			var age, status, special int
			if u.ship != nil {
				age, status, special = u.ship.Age, u.ship.Status, u.ship.Special
			} else {
				age, status, special = u.nampla.ItemQuantity[model.GU9], u.nampla.Status, u.nampla.ItemQuantity[36]
			}
			if age > 49 || status == model.ForcedJump || status == model.JumpedInCombat ||
				(special == nonCombatant && option != orders.GermWarfare) {
				total -= u.shotsLeft
				u.shotsLeft = 0
			}
		}

		ai := c.rnd(len(units)) - 1
		att := units[ai]
		ia := att.sp
		var attackerName string
		switch {
		case att.utype == unitShip:
			sh := att.ship
			attackerName = shipName(sh, c.truncate, !b.who[ia].fieldDistorted)
			if sh.Age > 49 || sh.Status == model.ForcedJump || sh.Status == model.JumpedInCombat ||
				(sh.Special == nonCombatant && option != orders.GermWarfare) {
				continue
			}
		case att.nampla != nil:
			attackerName = "PL " + att.nampla.Name
			if att.nampla.ItemQuantity[model.PD] == 0 {
				continue
			}
		default:
			// A ship marked as an attacked colony: fhc reads its FS count
			// where a colony keeps its PDs.
			attackerName = "PL " + att.ship.Name
			if att.ship.ItemQuantity[model.FS] == 0 {
				continue
			}
		}
		if att.surprised {
			continue
		}

		attSp := b.who[ia].sp
		attackerML, attackerGV := attSp.TechLevel[model.ML], attSp.TechLevel[model.GV]
		var targets []int
		for di, d := range units {
			if b.enemy[ia][d.sp] == 0 {
				continue
			}
			if d.utype == unitShip {
				sh := d.ship
				if sh.Age > 49 || sh.Status == model.ForcedJump || sh.Status == model.JumpedInCombat || sh.Special == nonCombatant {
					continue
				}
			} else if option == orders.PlanetAttack && d.nampla.ItemQuantity[model.PD] == 0 {
				continue
			}
			targets = append(targets, di)
		}
		if len(targets) == 0 {
			total -= att.shotsLeft
			att.shotsLeft = 0
			continue
		}

		// Choose the toughest of four random targets.
		di := targets[c.rnd(len(targets))-1]
		op1 := units[di].numShots * units[di].weaponDamage
		var others [3]int
		for k := range others {
			others[k] = targets[c.rnd(len(targets))-1]
		}
		for _, o := range others {
			if op2 := units[o].numShots * units[o].weaponDamage; op2 > op1 {
				di, op1 = o, op2
			}
		}
		def := units[di]
		jd := def.sp
		defSp := b.who[jd].sp
		defenderML := defSp.TechLevel[model.ML]
		var defenderName string
		switch {
		case def.utype == unitShip:
			defenderName = shipName(def.ship, c.truncate, !b.who[jd].fieldDistorted)
		case def.nampla != nil:
			defenderName = "PL " + def.nampla.Name
		default:
			defenderName = "PL " + def.ship.Name
		}

		if !headerPrinted {
			c.log.str(fmt.Sprintf("      Now doing round %d:\n", roundNumber))
			headerPrinted = true
		}

		// The more an attacker favours gravitics over military, the more
		// it uses forced jump units.
		gvml := attackerGV + attackerML
		if gvml <= 0 {
			gvml = 1
		}
		if c.rnd(100) < 50*attackerGV/gvml && att.utype == unitShip && def.utype == unitShip {
			if c.forcedJump(att, def, &total, b) {
				occurred = true
				continue
			}
		}
		if att.shotsLeft == 0 {
			continue
		}

		// Transports are fired on only 10% of the time, unless targeted.
		st := b.who[ia].specialTarget
		if def.utype == unitShip && def.ship.Class == model.TR && st != targetTransports && c.rnd(10) != 5 {
			continue
		}
		// A strategic target is fired on 75% of the time it is chosen.
		if st != 0 && c.rnd(100) < 76 {
			var skip bool
			switch {
			case st == targetPDs:
				skip = def.utype == unitShip
			case def.utype != unitShip:
				skip = true
			case st == targetStarbases:
				skip = def.ship.Class != model.BA
			case st == targetTransports:
				skip = def.ship.Class != model.TR
			case st == targetWarships:
				skip = def.ship.Class == model.TR || def.ship.Class == model.BA
			}
			if skip {
				continue
			}
		}

		att.shotsLeft--
		total--
		// Transports fire only 10% of the time.
		if att.utype == unitShip && att.ship.Class == model.TR && option != orders.GermWarfare && c.rnd(10) != 5 {
			continue
		}

		occurred = true
		fire := "        " + attackerName + " fires on " + defenderName
		if def.utype == unitNampla {
			fire += " defenses"
		}
		c.log.str(fire)

		combinedML := attackerML + defenderML
		if combinedML <= 0 {
			combinedML = 1
		}
		chance := (150 * attackerML) / combinedML
		shieldsUp := true
		if def.surprised {
			chance *= 2
			shieldsUp = false
		}
		if def.utype == unitShip && b.who[jd].fieldDistorted && def.ship.ItemQuantity[model.FD] == def.ship.Tonnage {
			chance = (3 * chance) / 4
		}
		chance = min(max(chance, 2), 98)
		if att.utype == unitShip {
			chance -= (2 * att.ship.Age * chance) / 100
		}

		damage := att.weaponDamage
		damage += ((26 - c.rnd(51)) * damage) / 100

		if option >= orders.PlanetBombardment {
			// Record the attempt; the results come after the rounds.
			if option == orders.Siege {
				def.utype = unitBesieged
			} else {
				def.utype = unitGenocide
			}
			b.xAttackedY[ia][jd] = true
			switch {
			case option == orders.PlanetBombardment:
				def.bombDamage += damage
			case option == orders.GermWarfare && att.utype == unitShip:
				b.germBombsUsed[ia][jd] += att.ship.ItemQuantity[model.GW]
				att.ship.ItemQuantity[model.GW] = 0
			case option == orders.GermWarfare && att.nampla != nil:
				b.germBombsUsed[ia][jd] += att.nampla.ItemQuantity[model.GW]
				att.nampla.ItemQuantity[model.GW] = 0
			case option == orders.GermWarfare:
				// A ship marked as an attacked colony: fhc uses its SG6
				// count where a colony keeps its germ warfare bombs.
				b.germBombsUsed[ia][jd] += att.ship.ItemQuantity[model.SG6]
				att.ship.ItemQuantity[model.SG6] = 0
			}
			continue
		}

		if c.rnd(100) <= chance {
			c.log.str(" and hits!\n")
		} else {
			c.log.str(" and misses!\n")
			continue
		}

		toShip := 0
		if shieldsUp {
			if def.utype == unitShip {
				toShields := (def.ship.DestY * damage) / 100
				toShip = damage - toShields
				def.shieldLeft -= toShields
				if def.shieldLeft > 0 {
					def.ship.DestY = (100 * def.shieldLeft) / max(def.shieldStrength, 1)
				} else {
					def.ship.DestY = 0
				}
			} else {
				def.shieldLeft -= damage
			}
		}

		destroyed, pct := 0, 0
		if !shieldsUp || def.shieldLeft < 0 || toShip > 0 {
			if shieldsUp {
				if def.utype == unitShip {
					damage = toShip
					if def.shieldLeft < 0 {
						damage -= def.shieldLeft
					}
				} else {
					damage = -def.shieldLeft
				}
			}
			pct = (50 * damage) / max(def.shieldStrength, 1)
			pct += ((c.rnd(51) - 26) * pct) / 100
			pct = min(pct, 100)
			if def.utype == unitShip {
				def.ship.Age += pct / 2
				if def.ship.Age > 49 {
					destroyed = 1
				}
			} else {
				pd := &def.nampla.ItemQuantity[model.PD]
				destroyed = max(min((pct*def.originalAgeOrPDs)/100, *pd), 1)
				*pd -= destroyed
			}
			def.shieldLeft = max(def.shieldLeft, 0)
		}

		hijack := b.enemy[ia][jd] == 2 && (option == orders.DeepSpaceFight || option == orders.PlanetAttack)
		fdsDestroyed := false
		switch {
		case destroyed != 0 && def.utype == unitShip:
			sh := def.ship
			c.log.toSummary = true
			if hijack {
				eu := hijackValue(sh, defSp, def.originalAgeOrPDs)
				attSp.EconUnits += eu
				c.log.str(fmt.Sprintf("        %s was successfully hijacked and will generate %d economic units for the hijackers.\n", defenderName, eu))
			} else {
				c.log.str("        " + defenderName + " was destroyed.\n")
			}
			// Hijacking a field-distorted ship names its real owner but
			// keeps its cargo.
			for i, q := range sh.ItemQuantity {
				if q > 0 {
					if i == model.FD {
						fdsDestroyed = true
					}
					if !hijack {
						sh.ItemQuantity[model.FD] = 0
					}
				}
			}
			c.log.toFile = false
			if hijack {
				c.log.str("          The hijacker was " + attackerName + ".\n")
			} else {
				c.log.str("          The killing blow was delivered by " + attackerName + ".\n")
			}
			c.log.toFile = true
			c.log.toSummary = false
			total -= def.shotsLeft
			def.shotsLeft, def.numShots = 0, 0
		case destroyed != 0:
			np := def.nampla
			c.log.toSummary = true
			if destroyed > 1 {
				c.log.str(fmt.Sprintf("        %d PDs on PL %s were destroyed by %s.\n", destroyed, np.Name, attackerName))
			} else {
				c.log.str(fmt.Sprintf("        %d PD on PL %s was destroyed by %s.\n", destroyed, np.Name, attackerName))
			}
			if np.ItemQuantity[model.PD] == 0 {
				total -= def.shotsLeft
				def.shotsLeft, def.numShots = 0, 0
				c.log.str("        All planetary defenses have been destroyed on " + defenderName + "!\n")
			}
			c.log.toSummary = false
		case pct > 0 && !hijack && def.utype == unitShip:
			// Cargo is damaged as the ship is.
			for i, q := range def.ship.ItemQuantity {
				if q <= 0 {
					continue
				}
				if lost := (pct * q) / 100; lost > 0 {
					def.ship.ItemQuantity[i] -= lost
					if i == model.FD {
						fdsDestroyed = true
					}
				}
			}
		}

		if fdsDestroyed && b.who[jd].fieldDistorted && def.ship.DestX == 0 {
			// The distortion field collapses: name the ship and its owner.
			c.log.toSummary = true
			what := "        Damage to "
			if hijack {
				what = "        Hijacking of "
			}
			c.log.str(what + defenderName + " caused collapse of distortion field. Real name of ship is " +
				shipName(def.ship, c.truncate, false) + " owned by SP " + defSp.Name + ".\n")
			c.log.toSummary = false
			def.ship.DestX = 127 // exposed
		}
	}

	for _, u := range units {
		u.surprised = false
	}
	return occurred
}

// hijackValue returns the economic units a hijacked ship is worth: its
// recycle value plus that of its cargo.
func hijackValue(sh *model.Ship, owner *model.Species, originalAge int) int {
	cost := model.ShipCost[sh.Class]
	if sh.Class == model.TR || sh.ShipType == model.Starbase {
		cost *= sh.Tonnage
	}
	if sh.ShipType == model.SubLight {
		cost = (3 * cost) / 4
	}
	var eu int
	if sh.Status == model.UnderConstruction {
		eu = (cost - sh.RemainingCost) / 2
	} else {
		eu = (3 * cost * (60 - originalAge)) / 200
	}
	for i, q := range sh.ItemQuantity {
		if q <= 0 {
			continue
		}
		switch i {
		case model.TP:
			eu += (q * model.ItemCost[i]) / max(2*owner.TechLevel[model.BI], 1)
		case model.RM:
			eu += q / 5
		default:
			eu += (q * model.ItemCost[i]) / 2
		}
	}
	return eu
}

// forcedJump tries the attacker's forced jump or forced misjump units on
// the defender. It reports false if the attacker is not a starbase or has
// too few units, and true otherwise, whether the attempt succeeds or not.
func (c *combatPhase) forcedJump(att, def *unit, total *int, b *battle) bool {
	ash := att.ship
	if ash.ShipType != model.Starbase {
		return false
	}
	fj, fm := ash.ItemQuantity[model.FJ], ash.ItemQuantity[model.FM]
	if fj == 0 && fm == 0 {
		return false
	}
	item, number := model.FJ, fj
	if fj == 0 || (fm > 0 && c.rnd(2) != 1) {
		item, number = model.FM, fm
	}

	dsh := def.ship
	if number < dsh.Tonnage || dsh.ShipType == model.Starbase {
		return false
	}
	attackerGV := b.who[att.sp].sp.TechLevel[model.GV]
	defenderGV := b.who[def.sp].sp.TechLevel[model.GV]
	chance := 2 * ((number - dsh.Tonnage) + (attackerGV - defenderGV))

	failure := c.rnd(100) > chance
	c.log.toSummary = !failure
	c.log.str("        " + shipName(ash, c.truncate, false) + " attempts to use " + model.ItemName[item] + "s against " +
		shipName(dsh, c.truncate, !b.who[def.sp].fieldDistorted))
	if failure {
		c.log.str(", but fails.\n")
		return true
	}
	c.log.str(", and succeeds!\n")
	c.log.toSummary = false

	var x, y, z int
	if item == model.FM {
		// Anywhere at all.
		x, y, z = c.rnd(100)-1, c.rnd(100)-1, c.rnd(100)-1
	} else {
		// A sector near the battle.
		near := func(v int) int {
			i := 3
			for i == 3 {
				i = c.rnd(5)
			}
			return max(v+i-3, 0)
		}
		x = near(b.x)
		y = near(b.y)
		z = near(b.z)
	}
	dsh.DestX, dsh.DestY, dsh.DestZ = x, y, z
	dsh.Status = model.ForcedJump
	dsh.PN = -1
	*total -= def.shotsLeft
	def.shotsLeft, def.numShots = 0, 0
	return true
}

// regenerateShields restores 5% plus a tenth of the life-support level of
// each unit's shields.
func regenerateShields(b *battle, act *action) {
	for _, u := range act.units {
		ls := b.who[u.sp].sp.TechLevel[model.LS]
		u.shieldLeft = min(u.shieldLeft+((ls/10+5)*u.shieldStrength)/100, u.shieldStrength)
	}
}

// withdrawalCheck makes ships jump away to their species' haven: ships older
// than their WITHDRAW age, and every ship of a fleet that has lost more than
// its WITHDRAW percentage. The jump itself is made in the jump phase.
func (c *combatPhase) withdrawalCheck(b *battle, act *action) {
	gone := make([]int, len(b.who))
	ships := make([]int, len(b.who))
	old := c.truncate
	c.truncate = false

	gonePast := func(sh *model.Ship) bool {
		return sh.Status == model.JumpedInCombat || sh.Status == model.ForcedJump || sh.Age > 49
	}
	withdraw := func(u *unit) {
		cb := b.who[u.sp]
		sh := u.ship
		u.numShots, u.shotsLeft = 0, 0
		sh.PN = 0
		c.log.both("        " + shipName(sh, c.truncate, !cb.fieldDistorted) + " jumps away from the battle.\n")
		sh.DestX, sh.DestY, sh.DestZ = cb.havenX, cb.havenY, cb.havenZ
		sh.Status = model.JumpedInCombat
	}

	for _, u := range act.units {
		if u.utype != unitShip {
			continue
		}
		cb, sh := b.who[u.sp], u.ship
		ships[u.sp]++
		if gonePast(sh) {
			gone[u.sp]++
			continue
		}
		if sh.ShipType != model.FTL {
			continue // cannot jump
		}
		age := cb.warshipWithdrawAge
		if sh.Class == model.TR {
			// Transports withdraw with the fleet unless given an age.
			if age = cb.transportWithdrawAge; age == 0 {
				continue
			}
		}
		if sh.Age > age {
			withdraw(u)
			gone[u.sp]++
		}
	}

	for _, u := range act.units {
		if u.utype != unitShip || u.ship.ShipType != model.FTL || gonePast(u.ship) {
			continue
		}
		cb := b.who[u.sp]
		loss := 101 // a percentage of 0 means withdraw at once
		if cb.fleetWithdrawPct != 0 {
			loss = (100 * gone[u.sp]) / ships[u.sp]
		}
		if loss > cb.fleetWithdrawPct {
			withdraw(u)
		}
	}
	c.truncate = old
}

// bombardment applies the damage a bombardment's simulated rounds did to a
// colony.
func (c *combatPhase) bombardment(u *unit, b *battle) {
	np := u.nampla
	totalPop := np.MiBase + np.MaBase
	if np.ItemQuantity[model.CU] > 0 {
		totalPop++
	}
	if totalPop < 1 {
		c.log.str("        The planet is completely uninhabited. There is nothing to bomb!\n")
		return
	}

	// Ten strike cruisers at ML 50 for ten rounds wipe out a colony.
	csDamage := 400 * power(model.ShipTonnage[model.CS])
	damage := u.bombDamage
	for damage > 1000 {
		damage /= 10
		csDamage /= 10
	}
	pct := 101
	if csDamage != 0 {
		pct = ((damage * 250000) / csDamage) / totalPop
	}
	if pct > 100 {
		pct = 101
	}

	newMi := np.MiBase - (pct*np.MiBase)/100
	newMa := np.MaBase - (pct*np.MaBase)/100
	newPop := np.PopUnits - (pct*np.PopUnits)/100
	if newMi == np.MiBase && newMa == np.MaBase && newPop == np.PopUnits {
		c.log.str("        Damage due to bombardment was insignificant.\n")
		return
	}

	owner := b.who[u.sp].sp
	if np.Status&model.HomePlanet != 0 {
		owner.HpOriginalBase = max(owner.HpOriginalBase, np.MiBase+np.MaBase)
	}

	if newMi <= 0 && newMa <= 0 && newPop <= 0 {
		c.log.str("        Everyone and everything was completely wiped out!\n")
		wipeOut(np, owner)
		return
	}

	c.log.str(fmt.Sprintf("        Mining base of PL %s went from %d.%d to %d.%d.\n", np.Name, np.MiBase/10, np.MiBase%10, newMi/10, newMi%10))
	np.MiBase = newMi
	c.log.str(fmt.Sprintf("        Manufacturing base of PL %s went from %d.%d to %d.%d.\n", np.Name, np.MaBase/10, np.MaBase%10, newMa/10, newMa%10))
	np.MaBase = newMa
	np.PopUnits = newPop

	for i, q := range np.ItemQuantity {
		lost := (pct * q) / 100
		if lost <= 0 {
			continue
		}
		np.ItemQuantity[i] -= lost
		were := " was"
		if lost > 1 {
			were = "s were"
		}
		c.log.str(fmt.Sprintf("        %d %s%s destroyed.\n", lost, model.ItemName[i], were))
	}
	if lost := (pct * np.Shipyards) / 100; lost > 0 {
		np.Shipyards -= lost
		were := " was"
		if lost > 1 {
			were = "s were"
		}
		c.log.str(fmt.Sprintf("        %d shipyard%s also destroyed.\n", lost, were))
	}
	checkPopulation(np)
}

// wipeOut empties a colony and deletes the owner's ships at its planet.
func wipeOut(np *model.Nampla, owner *model.Species) {
	np.MiBase, np.MaBase, np.PopUnits = 0, 0, 0
	np.SiegeEff, np.Shipyards, np.Hiding, np.Hidden, np.UseOnAmbush = 0, 0, 0, 0, 0
	if np.Status&model.HomePlanet != 0 {
		np.Status = model.HomePlanet
	} else {
		np.Status = model.Colony
	}
	np.ItemQuantity = [model.MaxItems]int{}
	for _, sh := range owner.Ships {
		if sh.X == np.X && sh.Y == np.Y && sh.Z == np.Z && sh.PN == np.PN {
			deleteShip(sh)
		}
	}
}

// checkPopulation sets or clears a colony's populated status from what is
// left on it.
func checkPopulation(np *model.Nampla) {
	total := np.MiBase + np.MaBase + np.IUsToInstall + np.AUsToInstall +
		np.ItemQuantity[model.PD] + np.ItemQuantity[model.CU] + np.PopUnits
	if total > 0 {
		np.Status |= model.Populated
	} else {
		np.Status &^= model.Populated | model.MiningColony | model.ResortColony
	}
}

// germWarfare resolves the germ warfare bombs attacker ai dropped on a
// colony. Each bomb may wipe the colony out; the attacker loots it.
func (c *combatPhase) germWarfare(ai int, u *unit, b *battle) {
	attCb, defCb := b.who[ai], b.who[u.sp]
	np := u.nampla
	chance := 50 + 2*(attCb.sp.TechLevel[model.BI]-defCb.sp.TechLevel[model.BI])
	bombs := b.germBombsUsed[ai][u.sp]
	success := false
	for i := 0; i < bombs; i++ {
		if c.rnd(100) <= chance {
			success = true
			break
		}
	}

	luck := "        Fortunately"
	if success {
		luck = "        Unfortunately"
	}
	c.log.str(luck + " for the " + defCb.sp.Name + " defenders of PL " + np.Name + ", the " + c.label(attCb) + " attackers ")
	if !success {
		msg := "failed"
		if bombs <= 0 {
			msg += " because they didn't have any germ warfare bombs"
		}
		c.log.str(msg + "!\n")
		return
	}
	c.log.str(fmt.Sprintf("succeeded, using %d germ warfare bombs. The defenders were wiped out!\n", bombs))

	loot := np.MiBase + np.MaBase
	if np.Status&model.HomePlanet != 0 {
		defCb.sp.HpOriginalBase = max(defCb.sp.HpOriginalBase, loot)
		loot *= 5
	}
	if loot > 0 {
		c.w.Transactions = append(c.w.Transactions, model.Transaction{
			Type:      model.LootingEUTransfer,
			Donor:     defCb.sp.ID,
			Recipient: attCb.sp.ID,
			Value:     loot,
			Name1:     defCb.sp.Name,
			Name2:     attCb.sp.Name,
			Name3:     np.Name,
		})
	}
	np.IUsToInstall, np.AUsToInstall = 0, 0
	wipeOut(np, defCb.sp)
}

// siege marks every besieged colony and records who besieges it with which
// ship.
func (c *combatPhase) siege(b *battle, act *action) error {
	for _, d := range act.units {
		if d.utype != unitBesieged {
			continue
		}
		if d.nampla == nil {
			// fhc dereferences a nil colony here.
			return fmt.Errorf("combat: ship %q besieged at %d %d %d is not a colony", d.ship.Name, b.x, b.y, b.z)
		}
		np := d.nampla
		np.SiegeEff = 1
		defSp := b.who[d.sp].sp
		for _, a := range act.units {
			if a.utype != unitShip || !b.xAttackedY[a.sp][d.sp] {
				continue
			}
			attSp := b.who[a.sp].sp
			c.w.Transactions = append(c.w.Transactions, model.Transaction{
				Type: model.BesiegePlanet,
				X:    np.X, Y: np.Y, Z: np.Z, PN: np.PN,
				Number1: attSp.ID, Name1: attSp.Name,
				Number2: defSp.ID, Name2: defSp.Name,
				Name3: a.ship.Name,
			})
		}
	}
	c.log.str("      Only those ships that actually remain in the system will take part in the siege.\n")
	return nil
}
