package engine

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/engine/rng"
	"github.com/mdhender/emdar/internal/model"
)

// The combat and strike phases. Both read their section's battle orders,
// add the species present in each battle sector, fight every battle, and
// declare enmity towards species that attacked an ally. They differ only in
// the section they read (START COMBAT or START STRIKES), what the logs call
// it, and the ENGAGE options the strike section accepts (the parser checks
// those).
// fhc: combatCommand and combat in internal/game/combat1.go.

// runCombat runs the combat phase.
func runCombat(_ context.Context, st *PhaseState) error {
	return runBattles(st, false)
}

// runStrike runs the strike phase.
func runStrike(_ context.Context, st *PhaseState) error {
	return runBattles(st, true)
}

const (
	maxBattles       = 50 // battle sectors in one phase, for all species
	maxEngageOptions = 20 // ENGAGE options one species gives for one battle
	nonCombatant     = 1  // Ship.Special for a ship that hides from battle
	havenUnset       = 127
)

// combatPhase is the state of one run of the combat or strike phase.
type combatPhase struct {
	w      *model.World
	rand   rng.Scoped
	strike bool
	log    combatLog
	// truncate leaves age and position out of ship names. Like the C
	// global, it carries over from one battle to the next.
	truncate bool
	// temp holds each species' log for the phase, keyed by species number,
	// until it is appended to the species log at the end.
	temp map[int]*bytes.Buffer
	// modified holds the species whose state fhc saves: those in a battle
	// or that declare an enmity. fhc keeps the others as they were.
	modified map[int]bool
	// makeEnemy[i][j] is set to the betrayed species' number when species
	// i+1 must declare species j+1 an enemy for attacking an ally.
	makeEnemy [model.MaxSpecies][model.MaxSpecies]int
}

// battle is one battle sector and the species fighting there.
type battle struct {
	x, y, z int
	who     []*combatant
	// enemy[i][j] is 1 if who[i] attacks who[j], 2 if it hijacks it.
	enemy           [][]int
	xAttackedY      [][]bool
	germBombsUsed   [][]int
	ambushTookPlace bool
}

// combatant is one species' part in a battle. A species that gives two
// BATTLE orders for the same sector takes part twice, as in the C engine.
type combatant struct {
	sp                   *model.Species
	summaryOnly          bool
	transportWithdrawAge int
	warshipWithdrawAge   int
	fleetWithdrawPct     int
	havenX, havenY       int
	havenZ               int
	specialTarget        int
	hijacker             bool
	// canBeSurprised is 0, 1, or 55 for a species that gave no battle
	// orders and that no one attacks.
	canBeSurprised int
	// enemies lists the species numbers the orders attack (positive) or
	// hijack (negative), ending at the first 0.
	enemies        [model.MaxSpecies]int
	engage         []engagement
	ambushAmount   int
	fieldDistorted bool
}

// engagement is an ENGAGE option and its planet.
type engagement struct {
	option orders.EngageOption
	planet int
}

// runBattles runs the combat phase, or the strike phase if strike is set.
func runBattles(st *PhaseState, strike bool) error {
	c := &combatPhase{w: st.World, rand: st.Rand, strike: strike, temp: map[int]*bytes.Buffer{}, modified: map[int]bool{}}
	c.log.init()
	// No ship hides from battle until a HIDE order says so.
	special := map[*model.Ship]int{}
	for _, sp := range speciesInOrder(c.w) {
		for _, sh := range sp.Ships {
			special[sh] = sh.Special
			sh.Special = 0
		}
	}
	battles, err := c.readOrders(st)
	if err != nil {
		return err
	}
	for _, b := range battles {
		c.join(b)
		c.setHavens(b)
		if err := c.fight(b); err != nil {
			return err
		}
	}
	c.declareEnmities()
	for _, sp := range speciesInOrder(c.w) {
		if t := c.temp[sp.ID]; t != nil {
			sp.Log = append(sp.Log, readlnCopy(t.Bytes())...)
		}
		if !c.modified[sp.ID] {
			for _, sh := range sp.Ships {
				sh.Special = special[sh]
			}
		}
	}
	return nil
}

// rnd returns a random number from 1 to max.
func (c *combatPhase) rnd(max int) int { return c.rand.Intn(max) + 1 }

// tempLog returns the species' log for the phase.
func (c *combatPhase) tempLog(speciesNumber int) *bytes.Buffer {
	t := c.temp[speciesNumber]
	if t == nil {
		t = &bytes.Buffer{}
		c.temp[speciesNumber] = t
	}
	return t
}

// located reports whether the locations index has the species in the sector.
func (c *combatPhase) located(speciesNumber, x, y, z int) bool {
	for _, l := range c.w.Locations {
		if l.S == speciesNumber && l.X == x && l.Y == y && l.Z == z {
			return true
		}
	}
	return false
}

// readOrders reads every species' battle orders, logging each one, and
// returns the battles they order.
func (c *combatPhase) readOrders(st *PhaseState) ([]*battle, error) {
	section := orders.SectionCombat
	header := "\nCombat orders:\n"
	if c.strike {
		section = orders.SectionStrike
		header = "\nStrike orders:\n"
	}
	g := orders.GrammarFor(section)
	var battles []*battle
	for _, sp := range speciesInOrder(c.w) {
		o := st.SectionOrders(sp.ID, g)
		if !o.Found {
			continue
		}
		c.log.file = c.tempLog(sp.ID)
		c.log.str(header)

		var bat *battle
		var me *combatant
		numEnemies := 0
		for _, e := range o.Entries {
			if _, ok := g.Verbs[e.Verb]; !ok {
				c.reject(e)
				continue
			}
			if e.Verb == orders.Battle {
				// A BATTLE order starts a new list of species to attack,
				// even if it is refused.
				numEnemies = 0
				if e.Err != nil {
					c.reject(e)
					continue
				}
				o := e.Order.(orders.BattleOrder)
				if !c.located(sp.ID, o.X, o.Y, o.Z) {
					c.ignore(e, "Your species is not at this location!")
					continue
				}
				c.log.str(fmt.Sprintf("  A battle order was issued for sector %d %d %d.\n", o.X, o.Y, o.Z))
				bat = nil
				for _, b := range battles {
					if b.x == o.X && b.y == o.Y && b.z == o.Z {
						bat = b
						break
					}
				}
				if bat == nil {
					if len(battles) == maxBattles {
						return nil, fmt.Errorf("combat: more than %d battles", maxBattles)
					}
					bat = &battle{x: o.X, y: o.Y, z: o.Z}
					battles = append(battles, bat)
				}
				me = bat.add(sp, false)
				continue
			}
			if me == nil {
				c.ignore(e, "Missing BATTLE command!")
				continue
			}

			switch e.Verb {
			case orders.Summary:
				me.summaryOnly = true
				c.log.str("    Summary mode was specified.\n")

			case orders.Withdraw:
				// A refused WITHDRAW keeps the values read before the bad
				// one.
				o := e.Order.(orders.WithdrawOrder)
				vals := []*int{&me.transportWithdrawAge, &me.warshipWithdrawAge, &me.fleetWithdrawPct}
				for i, v := range []int{o.TransportAge, o.WarshipAge, o.FleetPercentage}[:o.Set] {
					*vals[i] = v
				}
				if e.Err != nil {
					c.reject(e)
					continue
				}
				c.log.str(fmt.Sprintf("    Withdrawal conditions were set to %d %d %d.\n", o.TransportAge, o.WarshipAge, o.FleetPercentage))

			case orders.Haven:
				o := e.Order.(orders.HavenOrder)
				vals := []*int{&me.havenX, &me.havenY, &me.havenZ}
				for i, v := range []int{o.X, o.Y, o.Z}[:o.Set] {
					*vals[i] = v
				}
				if e.Err != nil {
					c.reject(e)
					continue
				}
				c.log.str(fmt.Sprintf("    Haven location set to sector %d %d %d.\n", o.X, o.Y, o.Z))

			case orders.Engage:
				if len(me.engage) >= maxEngageOptions {
					c.ignore(e, "Too many ENGAGE orders!")
					continue
				}
				if e.Err != nil {
					c.reject(e)
					continue
				}
				o := e.Order.(orders.EngageOrder)
				me.engage = append(me.engage, engagement{o.Option, o.Planet})
				msg := fmt.Sprintf("    Engagement order %d", o.Option)
				if o.Planet != 0 {
					msg += fmt.Sprintf(" %d", o.Planet)
				}
				c.log.str(msg + " was specified.\n")

			case orders.Hide:
				if e.Err != nil {
					c.reject(e)
					continue
				}
				sh := findShip(sp, e.Order.(orders.HideShipOrder).Ship)
				if sh == nil {
					c.ignore(e, "Invalid or missing ship name!")
					continue
				}
				if sh.Status != model.OnSurface {
					c.ignore(e, "Ship must be landed to HIDE!")
					continue
				}
				sh.Special = nonCombatant
				c.log.str("    " + shipName(sh, c.truncate, false) + " will attempt to stay out of the battle.\n")

			case orders.Target:
				if e.Err != nil {
					c.reject(e)
					continue
				}
				me.specialTarget = e.Order.(orders.TargetOrder).Target
				c.log.str(fmt.Sprintf("    Strategic target %d was specified.\n", me.specialTarget))

			case orders.Attack, orders.Hijack:
				hijack := e.Verb == orders.Hijack
				if hijack {
					// Even a refused HIJACK makes the species a hijacker.
					me.hijacker = true
				}
				if e.Err != nil {
					c.reject(e)
					continue
				}
				o := e.Order.(orders.AttackOrder)
				sign, verb := 1, "attack"
				if hijack {
					sign, verb = -1, "hijack"
				}
				if o.All {
					for i := 0; i < c.w.Galaxy.NumSpecies; i++ {
						n := i + 1
						if n == sp.ID || c.w.SpeciesByNumber(n) == nil || !model.ContactBit(sp.Enemy, i) {
							continue
						}
						if numEnemies == model.MaxSpecies {
							return nil, fmt.Errorf("combat: species %d: too many enemies to ATTACK or HIJACK", sp.ID)
						}
						me.enemies[numEnemies] = sign * n
						numEnemies++
					}
					c.log.str("    An order was given to " + verb + " all declared enemies.\n")
					continue
				}
				if numEnemies == model.MaxSpecies {
					return nil, fmt.Errorf("combat: species %d: too many enemies to ATTACK or HIJACK", sp.ID)
				}
				n, distortedName := 0, false
				if o.HasNumber {
					n = c.undistorted(o.Number)
					distortedName = n != 0
				}
				if n == 0 {
					if len(o.Name) < 5 {
						c.ignore(e, "Invalid species name!")
						continue
					}
					if n = c.matchSpecies(o.Name); n == 0 {
						c.ignore(e, "Invalid species name!")
						continue
					}
				}
				// A species that is not in the sector is logged but not
				// attacked.
				if c.located(n, bat.x, bat.y, bat.z) {
					me.enemies[numEnemies] = sign * n
					numEnemies++
				}
				name := ""
				if distortedName {
					name = strconv.Itoa(distortedNumber(c.w, n))
				} else {
					name = c.w.SpeciesByNumber(n).Name
				}
				c.log.str("    An order was given to " + verb + " SP " + name + ".\n")
			}
		}
		c.log.file = nil
	}
	return battles, nil
}

// reject logs the parser's refusal of an order.
func (c *combatPhase) reject(e orders.Entry) {
	c.log.file.WriteString(e.Err.(*orders.IgnoredError).Log())
}

// ignore logs the refusal of an order for reason.
func (c *combatPhase) ignore(e orders.Entry, reason string) {
	c.log.file.WriteString(orders.IgnoredLog(e.Line, reason))
}

// undistorted returns the species number whose distorted number is d, or 0.
// Like the C engine, it tries every possible species number.
func (c *combatPhase) undistorted(d int) int {
	for n := 1; n <= model.MaxSpecies; n++ {
		if distortedNumber(c.w, n) == d {
			return n
		}
	}
	return 0
}

// matchSpecies returns the number of the species whose name best matches
// name, allowing small spelling errors, or 0 if none matches well enough.
func (c *combatPhase) matchSpecies(name string) int {
	upper := upperASCII(name)
	best, bestScore, nextScore := 0, -9999, -9999
	for n := 1; n <= c.w.Galaxy.NumSpecies; n++ {
		sp := c.w.SpeciesByNumber(n)
		if sp == nil || sp.Name == "" {
			continue
		}
		if s := agrepScore(upperASCII(sp.Name), upper); s > bestScore {
			best, bestScore = n, s
		} else if s > nextScore {
			nextScore = s
		}
	}
	if best == 0 || !closeEnough(bestScore, nextScore, len(c.w.SpeciesByNumber(best).Name)) {
		return 0
	}
	return best
}

// add adds a species to the battle with the default orders: defend in
// place, warships withdraw at age 100, and so on.
func (b *battle) add(sp *model.Species, canBeSurprised bool) *combatant {
	cb := &combatant{
		sp:                 sp,
		warshipWithdrawAge: 100,
		fleetWithdrawPct:   100,
		havenX:             havenUnset,
		engage:             []engagement{{orders.DefenseInPlace, 0}},
	}
	if canBeSurprised {
		cb.canBeSurprised = 1
	}
	b.who = append(b.who, cb)
	return cb
}

// join adds to the battle every species in the sector that gave no orders
// for it, if it has ships in space or orbit there, or a populated colony that
// is not hidden or that an ENGAGE option attacks by name. Such a species
// defends in place and defends each of those colonies.
func (c *combatPhase) join(b *battle) {
	for _, l := range c.w.Locations {
		if l.X != b.x || l.Y != b.y || l.Z != b.z {
			continue
		}
		accounted := false
		for _, cb := range b.who {
			if cb.sp.ID == l.S {
				accounted = true
				break
			}
		}
		if accounted {
			continue
		}
		sp := c.w.SpeciesByNumber(l.S)
		if sp == nil {
			continue
		}

		found := false
		var planets []int
		for _, np := range sp.Namplas {
			if np.PN == 99 || np.X != b.x || np.Y != b.y || np.Z != b.z || np.Status&model.Populated == 0 {
				continue
			}
			if np.Hidden != 0 && !b.attacksPlanet(sp.ID, np.PN) {
				continue
			}
			found = true
			planets = append(planets, np.PN)
		}
		for _, sh := range sp.Ships {
			if sh.PN == 99 || sh.X != b.x || sh.Y != b.y || sh.Z != b.z {
				continue
			}
			switch sh.Status {
			case model.UnderConstruction, model.OnSurface, model.JumpedInCombat, model.ForcedJump:
				continue
			}
			found = true
			break
		}
		if !found {
			continue
		}
		cb := b.add(sp, true)
		for _, pn := range planets {
			cb.engage = append(cb.engage, engagement{orders.PlanetDefense, pn})
		}
	}
}

// attacksPlanet reports whether a species in the battle names the species
// in an ATTACK or HIJACK order and attacks the planet with an ENGAGE option.
func (b *battle) attacksPlanet(speciesNumber, pn int) bool {
	for _, cb := range b.who {
		for _, n := range cb.enemies {
			if n != speciesNumber && -n != speciesNumber {
				continue
			}
			for _, e := range cb.engage {
				if e.option >= orders.PlanetAttack && e.option <= orders.Siege && e.planet == pn {
					return true
				}
			}
		}
	}
	return false
}

// setHavens gives every species that gave no HAVEN order a random haven in
// a neighbouring sector.
func (c *combatPhase) setHavens(b *battle) {
	for _, cb := range b.who {
		if cb.havenX != havenUnset {
			continue
		}
		var i, j, k int
		for {
			i = b.x + 2 - c.rnd(3)
			j = b.y + 2 - c.rnd(3)
			k = b.z + 2 - c.rnd(3)
			if i != b.x || j != b.y || k != b.z {
				break
			}
		}
		cb.havenX, cb.havenY, cb.havenZ = i, j, k
	}
}

// autoEnemy marks, for every species allied with both the traitor and the
// species it attacked, that it must declare the traitor an enemy.
func (c *combatPhase) autoEnemy(traitor, betrayed int) {
	for _, sp := range speciesInOrder(c.w) {
		if model.ContactBit(sp.Ally, traitor-1) && model.ContactBit(sp.Ally, betrayed-1) &&
			model.ContactBit(sp.Contact, traitor-1) && model.ContactBit(sp.Contact, betrayed-1) {
			c.makeEnemy[sp.ID-1][traitor-1] = betrayed
		}
	}
}

// declareEnmities makes each species that was betrayed, or is allied with a
// betrayed species, declare the traitor an enemy, and logs a warning.
//
// fhc writes the warning after the last battle's summary log is closed, so
// only the species log gets it. The C engine writes it to that closed file
// as well, which is #72.
func (c *combatPhase) declareEnmities() {
	n := c.w.Galaxy.NumSpecies
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			betrayed := c.makeEnemy[i][j]
			if i == j || betrayed == 0 {
				continue
			}
			sp := c.w.SpeciesByNumber(i + 1)
			c.modified[sp.ID] = true
			sp.Ally[j/32] &^= uint32(1) << uint(j%32)
			model.SetSpeciesBit(&sp.Enemy, j+1)
			c.w.RecordContact(sp, j+1, c.w.Galaxy.TurnNumber+1, model.ContactCombat)
			c.log.file = c.tempLog(i + 1)
			c.log.str("\n!!! WARNING: Enmity has been automatically declared towards SP " + c.w.SpeciesByNumber(j+1).Name +
				" because they surprise-attacked SP " + c.w.SpeciesByNumber(betrayed).Name + "!\n")
		}
		c.log.file = nil
	}
}

// combatLog is the C engine's log output during combat: one line wrapper
// writing to the log file and, while toSummary is set, to the summary file.
type combatLog struct {
	wrap          logWrapper
	file, summary *bytes.Buffer
	toFile        bool
	toSummary     bool
	disabled      bool
}

func (l *combatLog) init() {
	l.wrap.startOfLine = true
	l.toFile = true
	l.wrap.write = func(b []byte) {
		if l.toFile && l.file != nil {
			l.file.Write(b)
		}
		if l.toSummary && l.summary != nil {
			l.summary.Write(b)
		}
	}
}

// str logs s, unless logging is disabled.
func (l *combatLog) str(s string) {
	if !l.disabled {
		l.wrap.str(s)
	}
}

// both writes s to the log and summary files directly, past the line
// wrapper and the flags, as the C engine's fprintf calls do.
func (l *combatLog) both(s string) {
	if l.file != nil {
		l.file.WriteString(s)
	}
	if l.summary != nil {
		l.summary.WriteString(s)
	}
}

// readlnCopy returns src as the C engine copies a log file line by line
// with readln: each line ends at its first carriage return or newline, which
// becomes a newline, and keeps only its first 255 bytes, which can drop the
// newline. A line longer than 1023 bytes is read in pieces.
func readlnCopy(src []byte) []byte {
	var out []byte
	for len(src) > 0 {
		n := 0
		for n < len(src) && n < fgetsMax {
			n++
			if src[n-1] == '\n' {
				break
			}
		}
		piece := src[:n]
		src = src[n:]
		if i := bytes.IndexAny(piece, "\r\n"); i >= 0 {
			piece = append(piece[:i:i], '\n')
		}
		if len(piece) > readlnMax {
			piece = piece[:readlnMax]
		}
		out = append(out, piece...)
	}
	return out
}

// The C engine's readln buffer limits: fgets reads at most fgetsMax bytes,
// and the caller keeps readlnMax of them.
const (
	fgetsMax  = 1023
	readlnMax = 255
)
