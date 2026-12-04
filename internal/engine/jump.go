package engine

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// The jump phase: each species' START JUMPS orders, run in species order.
// Ships jump between star systems, through their own or an ally's jump
// portal or a natural wormhole, or move one sector; species mark star
// systems as visited. A jump can go wrong: the further the jump and the
// older the ship, the likelier it is to mis-jump to a random nearby sector
// or self-destruct, unless it uses up a fail-safe jump unit. Ships that
// withdrew or were forced away during combat make their jump here too.
// fhc: jumpCommand and do_jump_orders in internal/game/jump.go, and the
// do_*_command routines they call.

// jumpPhase is the state of the jump phase: the order phase's, and two
// more things the C engine keeps in globals from one order to the next.
type jumpPhase struct {
	orderPhase
	// lastLine is the last order line read (original_line). A combat
	// withdrawal that runs after a species' orders quotes it when it is
	// refused.
	lastLine string
	// alienPortal is the last ally starbase looked at while searching for
	// a jump portal by its exact name (alien_portal). A jump through an
	// ally's portal records it as the portal used, even when the portal
	// was found with a spelling error and is another ship.
	alienPortal *model.Ship
}

// runJump runs the jump phase.
//
// A species with an orders file has its jump orders run, if the file has a
// START JUMPS section, and then its ships that left combat jump. A species
// with no orders file has its combat jumps made after every species' orders,
// under a heading of their own. A species whose orders file has no jump
// section gets both, as in the C engine: its combat jumps are made and logged
// after its (absent) orders, and any ship still waiting to jump (one refused
// because it was already at its destination) is tried again at the end.
func runJump(_ context.Context, st *PhaseState) error {
	j := &jumpPhase{orderPhase: orderPhase{w: st.World, rand: st.Rand}}
	g := orders.GrammarFor(orders.SectionJump)
	all := speciesInOrder(j.w)

	jumped := map[int]bool{}
	for _, sp := range all {
		src, ok := st.Orders[sp.ID]
		if !ok {
			continue
		}
		o := orders.Parse(src, g)
		if o.LastLine != "" {
			j.lastLine = o.LastLine
		}
		j.begin(sp)
		if o.Found {
			j.str("\nJump orders:\n")
			for _, e := range o.Entries {
				j.run(e)
			}
			jumped[sp.ID] = true
		}
		for _, sh := range sp.Ships {
			if sh.Status == model.ForcedJump || sh.Status == model.JumpedInCombat {
				j.combatJump(sh)
			}
		}
	}

	for _, sp := range all {
		if jumped[sp.ID] {
			continue
		}
		logged := false
		j.begin(sp)
		for _, sh := range sp.Ships {
			if sh.Status != model.ForcedJump && sh.Status != model.JumpedInCombat {
				continue
			}
			if !logged {
				logged = true
				j.str("\nWithdrawals and forced jumps during combat:\n")
			}
			j.combatJump(sh)
		}
	}
	return nil
}

// run runs one order of the section.
func (j *jumpPhase) run(e orders.Entry) {
	if e.Err != nil {
		j.direct(e.Err.(*orders.IgnoredError).Log())
		return
	}
	switch e.Verb {
	case orders.Jump:
		j.jump(e, false)
	case orders.Pjump:
		j.jump(e, true)
	case orders.Move:
		j.move(e)
	case orders.Visited:
		j.visited(e)
	case orders.Wormhole:
		j.wormhole(e)
	}
}

// visitStar marks the star system at x y z as visited by the species,
// recording the visit if it is the first. It reports false if there is no
// star there.
// fhc: star_visited.
func (j *jumpPhase) visitStar(x, y, z int, src model.VisitSource) bool {
	for _, s := range j.w.Systems {
		if s.X == x && s.Y == y && s.Z == z {
			j.w.RecordVisit(j.sp.ID, j.w.Galaxy.TurnNumber+1, s, src)
			return true
		}
	}
	return false
}

// portal is the starbase a PJUMP order jumps through.
type portal struct {
	units, age, gv int
	name           string
	// owner is the ally that owns the starbase, or nil for the species'
	// own.
	owner *model.Species
}

// jump runs a JUMP order, or a PJUMP order when viaPortal is set.
// fhc: do_JUMP_command.
func (j *jumpPhase) jump(e orders.Entry, viaPortal bool) {
	o := e.Order.(orders.ShipOrder)
	sh, sc := j.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		j.ignore(e, "Invalid ship name in JUMP or PJUMP command.")
		return
	}
	if disbandedShip(j.sp, sh) {
		j.ignore(e, "This ship is salvage of a disbanded colony!")
		return
	}
	if sh.Status == model.ForcedJump || sh.Status == model.JumpedInCombat {
		// The ship goes where combat sent it, whatever the order says.
		j.jumpTo(e.Line, sh, place{x: sh.DestX, y: sh.DestY, z: sh.DestZ}, nil)
		return
	}
	name := shipNameTruncated(sh)
	if sh.Status == model.UnderConstruction {
		j.ignore(e, name+" is still under construction!")
		return
	}
	if sh.ShipType == model.Starbase || (!viaPortal && sh.ShipType == model.SubLight) {
		j.ignore(e, name+" cannot make an interstellar jump!")
		return
	}
	if sh.JustJumped != 0 {
		j.ignore(e, name+" already jumped or moved this turn!")
		return
	}

	start := sc.Pos()
	dest, ok := j.getLocation(sc)
	if !ok && viaPortal {
		sc.SetPos(start)
		sc.FixSeparator()
		dest, ok = j.getLocation(sc)
	}
	if !ok {
		j.ignore(e, "Invalid destination in JUMP or PJUMP command.")
		return
	}

	var via *portal
	if viaPortal {
		pt, ok := j.jumpPortal(sc, sh)
		if !ok {
			j.ignore(e, "Invalid starbase name in PJUMP command.")
			return
		}
		if pt.units < sh.Tonnage {
			j.ignore(e, "Starbase does not have enough Jump Portal Units!")
			return
		}
		via = &pt
	}
	j.jumpTo(e.Line, sh, dest, via)
}

// combatJump makes the jump of a ship that withdrew or was forced away
// during combat, after its species' orders.
func (j *jumpPhase) combatJump(sh *model.Ship) {
	j.jumpTo(j.lastLine, sh, place{x: sh.DestX, y: sh.DestY, z: sh.DestZ}, nil)
}

// jumpTo makes a ship's jump to dest, through via if it is not nil. line is
// the order line a refusal quotes.
// fhc: do_JUMP_command, from do_jump.
func (j *jumpPhase) jumpTo(line string, sh *model.Ship, dest place, via *portal) {
	x, y, z := dest.x, dest.y, dest.z
	name := shipNameTruncated(sh)
	if x == sh.X && y == sh.Y && z == sh.Z {
		j.direct(orders.IgnoredLog(line, name+" was already at specified x,y,z."))
		return
	}
	sh.JustJumped = 1

	// The chance of a mishap, in hundredths of a percent, grows with the
	// square of the distance and the age of the ship or portal.
	age, gv := sh.Age, j.sp.TechLevel[model.GV]
	if via != nil {
		age, gv = via.age, via.gv
	}
	dx, dy, dz := x-sh.X, y-sh.Y, z-sh.Z
	mishap := 100 * (dx*dx + dy*dy + dz*dz) / gv
	if mishap > 10000 {
		mishap = 10000
	} else if age > 0 {
		success := 10000 - mishap
		success = max(success-(2*age*success)/100, 0)
		mishap = 10000 - success
	}

	j.str("    " + name + " will try to jump to ")
	if dest.nampla == nil {
		j.str(fmt.Sprintf("%d %d %d", x, y, z))
	} else {
		j.str("PL " + dest.nampla.Name)
	}
	if via != nil {
		j.str(" via jump portal " + via.name)
		if via.owner != nil {
			j.w.Transactions = append(j.w.Transactions, model.Transaction{
				Type: model.AlienJumpPortalUsage, Number1: via.owner.ID,
				Name1: j.sp.Name, Name2: name, Name3: shipNameTruncated(j.alienPortal),
			})
		}
	}
	j.str(fmt.Sprintf(" (%d.%02d%%).\n", mishap/100, mishap%100))

	for j.rnd(10000) <= mishap {
		if sh.ItemQuantity[model.FS] == 0 {
			j.mishap(sh, x, y, z, mishap)
			return
		}
		// A fail-safe jump unit is used up, and the ship tries again.
		j.w.Transactions = append(j.w.Transactions, model.Transaction{
			Type: model.ShipMishap, Value: 4, Number1: j.sp.ID, Name1: name,
		})
		sh.ItemQuantity[model.FS]--
	}
	status := model.InDeepSpace
	if dest.pn > 0 {
		status = model.InOrbit
	}
	sh.X, sh.Y, sh.Z, sh.PN, sh.Status = x, y, z, dest.pn, status
	j.visitStar(x, y, z, model.VisitJump)
}

// mishap handles a jump to x y z that went wrong with no fail-safe unit to
// fall back on: the ship mis-jumps to a random sector near its
// destination, or self-destructs. A ship forced to jump always
// self-destructs.
func (j *jumpPhase) mishap(sh *model.Ship, x, y, z, chance int) {
	name := shipNameTruncated(sh)
	if sh.Status == model.ForcedJump || j.rnd(10000) <= chance {
		j.w.Transactions = append(j.w.Transactions, model.Transaction{
			Type: model.ShipMishap, Value: 2, Number1: j.sp.ID, Name1: name,
		})
		deleteShip(sh)
		return
	}

	// The miss grows with the distance along each axis and the chance of
	// a mishap, and stays inside the galaxy.
	maxXYZ := 2*j.w.Galaxy.Radius - 1
	near := func(from, to int) int {
		d := max(2*chance*max(from-to, to-from)/10000, 3)
		v := -1
		for v < 0 || v > maxXYZ {
			v = to - j.rnd(d) + j.rnd(d)
		}
		return v
	}
	var tx, ty, tz int
	for {
		tx, ty, tz = near(sh.X, x), near(sh.Y, y), near(sh.Z, z)
		if tx != x || ty != y || tz != z {
			break
		}
	}
	j.w.Transactions = append(j.w.Transactions, model.Transaction{
		Type: model.ShipMishap, Value: 3, Number1: j.sp.ID, Name1: name, X: tx, Y: ty, Z: tz,
	})
	sh.X, sh.Y, sh.Z, sh.PN, sh.Status = tx, ty, tz, 0, model.InDeepSpace
	j.visitStar(tx, ty, tz, model.VisitMishap)
}

// jumpPortal reads the starbase a PJUMP order names: one of the species'
// own, wherever it is, or an ally's at the jumping ship's sector. An ally's
// is looked for by its exact name when the order gives it as "BAS name",
// and then allowing spelling errors.
// fhc: get_jump_portal.
func (j *jumpPhase) jumpPortal(sc *orders.Scanner, sh *model.Ship) (portal, bool) {
	start := sc.Pos()
	ref := sc.NameRef()
	if own, _ := j.findShipRef(ref, start); own != nil {
		if own.ShipType != model.Starbase {
			return portal{}, false
		}
		return portal{units: own.ItemQuantity[model.JP], age: own.Age, gv: j.sp.TechLevel[model.GV], name: shipNameTruncated(own)}, true
	}

	w, bit := contactMask(j.sp.ID)
	var allies []*model.Species
	for _, other := range speciesInOrder(j.w) {
		if other != j.sp && other.Ally[w]&bit != 0 {
			allies = append(allies, other)
		}
	}
	usable := func(base *model.Ship) bool {
		return base.ShipType == model.Starbase && base.X == sh.X && base.Y == sh.Y && base.Z == sh.Z && base.PN != 99
	}
	ally := func(other *model.Species, base *model.Ship) portal {
		return portal{units: base.ItemQuantity[model.JP], age: base.Age, gv: other.TechLevel[model.GV],
			name: shipNameTruncated(base) + " owned by SP " + other.Name, owner: other}
	}

	if ref.Abbr.Kind == orders.AbbrShip && ref.Abbr.Index == model.BA {
		name := upperASCII(ref.Name)
		for _, other := range allies {
			for _, base := range other.Ships {
				j.alienPortal = base
				if usable(base) && upperASCII(base.Name) == name {
					return ally(other, base), true
				}
			}
		}
	}
	for _, other := range allies {
		if base, _ := j.findShipIn(other.Ships, ref, start); base != nil && usable(base) {
			if j.alienPortal == nil {
				// The C engine would crash recording the jump.
				j.alienPortal = base
			}
			return ally(other, base), true
		}
	}
	return portal{}, false
}

// move runs a MOVE order: a ship moves one sector along one axis, without
// the risks of a jump.
// fhc: do_MOVE_command.
func (j *jumpPhase) move(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, sc := j.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		j.ignore(e, "Invalid ship name in MOVE command.")
		return
	}
	if j.inTransit(e, sh, "Ship is still under construction.") {
		return
	}
	if sh.JustJumped != 0 {
		j.ignore(e, shipNameTruncated(sh)+" already jumped or moved this turn!")
		return
	}
	if disbandedShip(j.sp, sh) {
		j.ignore(e, "This ship is salvage of a disbanded colony!")
		return
	}
	dest, ok := j.getLocation(sc)
	if !ok || dest.nampla != nil {
		j.ignore(e, "You may not use a planet name in MOVE command.")
		return
	}
	x, y, z := dest.x, dest.y, dest.z
	if abs(x-sh.X)+abs(y-sh.Y)+abs(z-sh.Z) > 1 {
		j.ignore(e, "Destination is too far in MOVE command.")
		return
	}
	sh.X, sh.Y, sh.Z, sh.PN, sh.Status = x, y, z, 0, model.InDeepSpace
	sh.JustJumped = 50
	j.visitStar(x, y, z, model.VisitMove)
	j.str(fmt.Sprintf("    %s moved to sector %d %d %d.\n", shipNameTruncated(sh), x, y, z))
}

func abs(n int) int { return max(n, -n) }

// visited runs a VISITED order.
// fhc: do_VISITED_command.
func (j *jumpPhase) visited(e orders.Entry) {
	pl, ok := j.location(e.Order.(orders.VisitedOrder).Location)
	if !ok {
		j.ignore(e, "Invalid coordinates in VISITED command.")
		return
	}
	if !j.visitStar(pl.x, pl.y, pl.z, model.VisitOrder) {
		j.ignore(e, "There is no star system at these coordinates.")
		return
	}
	j.str(fmt.Sprintf("    The star system at %d %d %d was marked as visited.\n", pl.x, pl.y, pl.z))
}

// wormhole runs a WORMHOLE order: a ship jumps through the natural wormhole
// at its star to the star at the other end, safely, and orbits the planet
// the order names if it is there.
// fhc: do_WORMHOLE_command.
func (j *jumpPhase) wormhole(e orders.Entry) {
	o := e.Order.(orders.ShipOrder)
	sh, sc := j.shipOrderShip(e, o.Ship, o.Fix)
	if sh == nil {
		j.ignore(e, "Invalid ship name in WORMHOLE command.")
		return
	}
	if disbandedShip(j.sp, sh) {
		j.ignore(e, "This ship is salvage of a disbanded colony!")
		return
	}
	name := shipNameTruncated(sh)
	if sh.Status == model.UnderConstruction {
		j.ignore(e, name+" is still under construction!")
		return
	}
	if sh.JustJumped != 0 {
		j.ignore(e, name+" already jumped or moved this turn!")
		return
	}
	var star *model.System
	for _, s := range j.w.Systems {
		if s.X == sh.X && s.Y == sh.Y && s.Z == sh.Z {
			star = s
			break
		}
	}
	if star == nil || !star.WormHere {
		j.ignore(e, "There is no wormhole at ship's location!")
		return
	}

	dest, _ := j.getLocation(sc)
	np := dest.nampla
	if np != nil && (np.X != star.WormX || np.Y != star.WormY || np.Z != star.WormZ) {
		j.direct("!!! WARNING - Destination planet is not at other end of wormhole!\n")
		np = nil
	}
	j.str(fmt.Sprintf("    %s will jump via natural wormhole at %d %d %d", name, sh.X, sh.Y, sh.Z))
	sh.PN, sh.Status = 0, model.InDeepSpace
	if np != nil {
		j.str(" to PL " + np.Name)
		sh.PN, sh.Status = np.PN, model.InOrbit
	}
	j.str(".\n")
	sh.X, sh.Y, sh.Z = star.WormX, star.WormY, star.WormZ
	sh.JustJumped = 99
	j.w.WormholeDests = append(j.w.WormholeDests, model.WormholeDest{
		SpeciesID: j.sp.ID,
		X:         star.X,
		Y:         star.Y,
		Z:         star.Z,
		Turn:      j.w.Galaxy.TurnNumber + 1,
		Seq:       len(j.w.WormholeDests),
		DestX:     star.WormX,
		DestY:     star.WormY,
		DestZ:     star.WormZ,
	})
	for _, end := range j.w.Systems {
		if end.X == star.WormX && end.Y == star.WormY && end.Z == star.WormZ {
			if end.WormHere && end.WormX == star.X && end.WormY == star.Y && end.WormZ == star.Z {
				j.w.WormholeDests = append(j.w.WormholeDests, model.WormholeDest{
					SpeciesID: j.sp.ID,
					X:         end.X,
					Y:         end.Y,
					Z:         end.Z,
					Turn:      j.w.Galaxy.TurnNumber + 1,
					Seq:       len(j.w.WormholeDests),
					DestX:     end.WormX,
					DestY:     end.WormY,
					DestZ:     end.WormZ,
				})
			}
			break
		}
	}
	j.visitStar(sh.X, sh.Y, sh.Z, model.VisitWormhole)
}
