package behaviour_test

import (
	"fmt"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

// checkInvariants returns every game invariant the step breaks. play runs it
// after every phase of every game, so each test that plays a phase checks
// them.
//
// The state invariants hold in any state: no negative population,
// inventories, economic units or tech levels; every colony on a planet that
// exists; every ship in exactly one valid place and within its cargo
// capacity; no two live ships or colonies of one species with the same name.
//
// The phase invariants say what a phase may change: the turn number moves
// only in finish, by one; locations changes no species; jump changes no
// colony, economic units or cargo but the fail-safe units a mishap uses;
// production and finish are the only phases that make items (see
// checkItemsNotMade); and outside combat, production and finish the species'
// economic units add up to the same total, as SEND only moves them.
func checkInvariants(s step) []string {
	var errs []string
	fail := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	w := s.after

	if len(w.Species) != len(s.before.Species) {
		fail("the number of species changed from %d to %d", len(s.before.Species), len(w.Species))
	}
	wantTurn := s.before.Galaxy.TurnNumber
	if s.phase == engine.PhaseFinish {
		wantTurn++
	}
	if w.Galaxy.TurnNumber != wantTurn {
		fail("turn number is %d, want %d", w.Galaxy.TurnNumber, wantTurn)
	}

	systems := map[[3]int]*model.System{}
	for _, sys := range w.Systems {
		systems[[3]int{sys.X, sys.Y, sys.Z}] = sys
	}
	for _, sp := range w.Species {
		who := fmt.Sprintf("SP %s", sp.Name)
		if sp.EconUnits < 0 {
			fail("%s has %d economic units", who, sp.EconUnits)
		}
		for i := range sp.TechLevel {
			if sp.TechLevel[i] < 0 || sp.TechKnowledge[i] < 0 || sp.TechEps[i] < 0 {
				fail("%s has %s level %d, knowledge %d, experience %d", who, model.TechName[i], sp.TechLevel[i], sp.TechKnowledge[i], sp.TechEps[i])
			}
		}
		names := map[string]bool{}
		for _, np := range sp.Namplas {
			if np.PN == 99 {
				continue
			}
			what := fmt.Sprintf("%s PL %s", who, np.Name)
			if names["PL "+np.Name] {
				fail("%s: two colonies have this name", what)
			}
			names["PL "+np.Name] = true
			if np.Planet == nil {
				fail("%s is at %d %d %d #%d, where there is no planet", what, np.X, np.Y, np.Z, np.PN)
			}
			if np.PopUnits < 0 || np.MiBase < 0 || np.MaBase < 0 || np.Shipyards < 0 {
				fail("%s has population %d, mining base %d, manufacturing base %d, shipyards %d", what, np.PopUnits, np.MiBase, np.MaBase, np.Shipyards)
			}
			if np.IUsToInstall < 0 || np.AUsToInstall < 0 || np.AutoIUs < 0 || np.AutoAUs < 0 {
				fail("%s has negative units to install", what)
			}
			checkItems(fail, what, np.ItemQuantity)
		}
		for _, sh := range sp.Ships {
			if sh.PN == 99 {
				continue
			}
			what := fmt.Sprintf("%s ship %s", who, sh.Name)
			if names["SH "+sh.Name] {
				fail("%s: two ships have this name", what)
			}
			names["SH "+sh.Name] = true
			checkItems(fail, what, sh.ItemQuantity)
			if free := freeCapacity(sh); free < 0 {
				fail("%s carries %d more than it can", what, -free)
			}
			if msg := checkShipLocation(sh, systems, sp); msg != "" {
				fail("%s %s", what, msg)
			}
		}
	}

	errs = append(errs, checkPhaseChanges(s)...)
	return errs
}

// checkItems reports any negative item quantity.
func checkItems(fail func(string, ...any), what string, items [model.MaxItems]int) {
	for i, n := range items {
		if n < 0 {
			fail("%s has %d %s", what, n, model.ItemAbbr[i])
		}
	}
}

// freeCapacity returns how much more a ship can carry: a transport carries
// (10 + tonnage/2) × tonnage, a starbase 10 × tonnage, any other ship its
// tonnage, less each item's carry capacity.
func freeCapacity(sh *model.Ship) int {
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

// checkShipLocation describes what is wrong with where sh is, or returns "".
// A ship is in exactly one place: at coordinates from 0 to 99, and either in
// deep space (orbit 0) or at a planet of a star system (on its surface, in
// orbit, or under construction at one of the species' colonies). A ship that
// jumped or was forced to jump in combat is still at a star or in deep
// space.
//
// The coordinates are not bounded by the galaxy's radius: a forced misjump
// in combat sends a ship anywhere from 0 to 99 on each axis, as the C engine
// does (combat.c, forced_jump_units_used).
func checkShipLocation(sh *model.Ship, systems map[[3]int]*model.System, sp *model.Species) string {
	if sh.X < 0 || sh.Y < 0 || sh.Z < 0 || sh.X > 99 || sh.Y > 99 || sh.Z > 99 {
		return fmt.Sprintf("is at %d %d %d, outside the coordinate space", sh.X, sh.Y, sh.Z)
	}
	sys := systems[[3]int{sh.X, sh.Y, sh.Z}]
	switch sh.Status {
	case model.InDeepSpace:
		if sh.PN != 0 {
			return fmt.Sprintf("is in deep space at orbit %d", sh.PN)
		}
	case model.OnSurface, model.InOrbit, model.UnderConstruction:
		if sys == nil || sh.PN < 1 || sh.PN > len(sys.Planets) {
			return fmt.Sprintf("has status %d at %d %d %d #%d, where there is no planet", sh.Status, sh.X, sh.Y, sh.Z, sh.PN)
		}
		if sh.Status == model.UnderConstruction && !hasColonyAt(sp, sh.X, sh.Y, sh.Z, sh.PN) {
			return fmt.Sprintf("is under construction at %d %d %d #%d, where its species has no colony", sh.X, sh.Y, sh.Z, sh.PN)
		}
	case model.JumpedInCombat, model.ForcedJump:
		if sh.PN != 0 && (sys == nil || sh.PN > len(sys.Planets)) {
			return fmt.Sprintf("has status %d at %d %d %d #%d, where there is no planet", sh.Status, sh.X, sh.Y, sh.Z, sh.PN)
		}
	default:
		return fmt.Sprintf("has unknown status %d", sh.Status)
	}
	return ""
}

// hasColonyAt reports whether sp has a live colony at the given planet.
func hasColonyAt(sp *model.Species, x, y, z, pn int) bool {
	for _, np := range sp.Namplas {
		if np.PN != 99 && np.X == x && np.Y == y && np.Z == z && np.PN == pn {
			return true
		}
	}
	return false
}

// checkPhaseChanges returns the phase invariants the step breaks.
func checkPhaseChanges(s step) []string {
	var errs []string
	fail := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }
	for _, after := range s.after.Species {
		before := s.before.SpeciesByNumber(after.ID)
		if before == nil {
			fail("species %d appeared", after.ID)
			continue
		}
		who := "SP " + after.Name
		switch s.phase {
		case engine.PhaseLocations, engine.PhaseStrikeLocs:
			if speciesState(before) != speciesState(after) {
				fail("%s changed in a locations phase", who)
			}
		case engine.PhaseJump:
			if namplaState(before) != namplaState(after) {
				fail("%s's colonies changed in the jump phase", who)
			}
			if before.EconUnits != after.EconUnits {
				fail("%s's economic units changed in the jump phase from %d to %d", who, before.EconUnits, after.EconUnits)
			}
			for _, sh := range after.Ships {
				old := liveShip(before, sh.Name)
				if old == nil || sh.PN == 99 {
					continue
				}
				// A mishap uses up a fail-safe jump unit instead.
				cargo := old.ItemQuantity
				cargo[model.FS] = sh.ItemQuantity[model.FS]
				if cargo != sh.ItemQuantity || sh.ItemQuantity[model.FS] > old.ItemQuantity[model.FS] {
					fail("%s ship %s's cargo changed in the jump phase", who, sh.Name)
				}
			}
		}
	}
	if s.phase != engine.PhaseProduction && s.phase != engine.PhaseFinish {
		checkItemsNotMade(s, fail)
	}
	switch s.phase {
	case engine.PhaseLocations, engine.PhasePreDeparture, engine.PhaseJump, engine.PhasePostArrival, engine.PhaseStrikeLocs:
		if b, a := totalEUs(s.before), totalEUs(s.after); a != b {
			fail("all species' economic units went from %d to %d in %s", b, a, s.phase)
		}
	}
	return errs
}

// totalEUs sums all species' economic units.
func totalEUs(w *model.World) int {
	n := 0
	for _, sp := range w.Species {
		n += sp.EconUnits
	}
	return n
}

// checkItemsNotMade checks that outside production and finish no item is
// made: for each item, what species gain (a transfer between their own
// ships and colonies does not count) is no more than what other species
// lose, as when a ship is hijacked in combat. Colonist, mining and
// manufacturing units are left out: DISBAND turns a colony's base into
// them.
func checkItemsNotMade(s step, fail func(string, ...any)) {
	var gained, lost [model.MaxItems]int
	for _, after := range s.after.Species {
		before := s.before.SpeciesByNumber(after.ID)
		if before == nil {
			continue
		}
		tb, ta := itemTotals(before), itemTotals(after)
		for i := range tb {
			if d := ta[i] - tb[i]; d > 0 {
				gained[i] += d
			} else {
				lost[i] -= d
			}
		}
	}
	for i := range gained {
		if i == model.CU || i == model.IU || i == model.AU {
			continue
		}
		if gained[i] > lost[i] {
			fail("%d %s were made in %s (species gained %d and lost %d)", gained[i]-lost[i], model.ItemAbbr[i], s.phase, gained[i], lost[i])
		}
	}
}

// itemTotals sums each item over a species' live colonies and ships.
func itemTotals(sp *model.Species) [model.MaxItems]int {
	var t [model.MaxItems]int
	for _, np := range sp.Namplas {
		if np.PN != 99 {
			for i, n := range np.ItemQuantity {
				t[i] += n
			}
		}
	}
	for _, sh := range sp.Ships {
		if sh.PN != 99 {
			for i, n := range sh.ItemQuantity {
				t[i] += n
			}
		}
	}
	return t
}

// liveShip returns sp's ship with the given name, or nil.
func liveShip(sp *model.Species, name string) *model.Ship {
	for _, sh := range sp.Ships {
		if sh.PN != 99 && sh.Name == name {
			return sh
		}
	}
	return nil
}

// speciesState renders everything about a species except its log. The
// contact, ally and enemy words keep only the bits of species that can
// exist: ENEMY ALL sets the rest too, and an export does not keep them.
func speciesState(sp *model.Species) string {
	c := *sp
	c.Log = nil
	c.Namplas, c.Ships = nil, nil
	for _, bits := range []*[model.NumContactWords]uint32{&c.Contact, &c.Ally, &c.Enemy} {
		for i := model.MaxSpecies; i < 32*model.NumContactWords; i++ {
			bits[i/32] &^= 1 << (i % 32)
		}
	}
	return fmt.Sprintf("%+v %s %s", c, namplaState(sp), shipState(sp))
}

// namplaState renders a species' colonies, without the planet pointers.
func namplaState(sp *model.Species) string {
	var s string
	for _, np := range sp.Namplas {
		c := *np
		c.Planet = nil
		s += fmt.Sprintf("%+v\n", c)
	}
	return s
}

// shipState renders a species' ships.
func shipState(sp *model.Species) string {
	var s string
	for _, sh := range sp.Ships {
		s += fmt.Sprintf("%+v\n", *sh)
	}
	return s
}
