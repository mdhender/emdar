package engine

// The gamemaster's read-only views of a game: `list`, `scan`, `scan-near`
// and `show`. Each returns the text fhc prints for the same state, less
// fhc's "loading data" lines. Where the C engine has a bug that changes what
// a view shows, the view keeps it, as WORKFLOW.md asks, and names the
// upstream issue.

import (
	"fmt"
	"math"
	"strings"

	"github.com/mdhender/emdar/internal/model"
)

// Star types (mirrors const.h).
const (
	dwarf      = 1
	degenerate = 2
)

// flatPlanets returns every planet of w in system order, as fhc's
// planets.dat holds them, and the index of each system's first planet.
func flatPlanets(w *model.World) ([]*model.Planet, map[*model.System]int) {
	var flat []*model.Planet
	first := map[*model.System]int{}
	for _, s := range w.Systems {
		first[s] = len(flat)
		flat = append(flat, s.Planets...)
	}
	return flat, first
}

// gasList writes a planet's atmosphere as the C engine lists it.
func gasList(b *strings.Builder, p *model.Planet) {
	n := 0
	for i := 0; i < 4; i++ {
		if p.GasPercent[i] > 0 {
			if n > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(b, "%s(%d%%)", model.GasString[p.Gas[i]], p.GasPercent[i])
			n++
		}
	}
	if n == 0 {
		b.WriteString("No atmosphere")
	}
}

// stellarType returns a star's type, color and size letters.
func stellarType(s *model.System) string {
	return fmt.Sprintf("%c%c%c", starTypeChars[s.Type], starColorChars[s.Color], starSizeChars[s.Size])
}

// ListGalaxy lists every star system of the galaxy and, with planets, their
// planets, then a summary. With wormholes and without planets, it lists
// each natural wormhole once instead.
// fhc: listCommand (list galaxy).
func ListGalaxy(w *model.World, planets, wormholes bool) string {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	flat, first := flatPlanets(w)
	var typeCount [10]int
	totalPlanets, wormStars := 0, 0
	cleared := map[*model.System]bool{} // far ends of wormholes already listed
	for si, star := range w.Systems {
		if !wormholes {
			if planets {
				pr("System #%d:\t", si+1)
			}
			pr("x = %d\ty = %d\tz = %d", star.X, star.Y, star.Z)
			pr("\tstellar type = %s", stellarType(star))
			if planets {
				pr("\t%d planets.", len(star.Planets))
			}
			pr("\n")
			if len(star.Planets) == 0 {
				pr("\tStar #%d went nova! All planets were blown away!\n", si+1)
			}
		}
		totalPlanets += len(star.Planets)
		typeCount[star.Type]++

		if star.WormHere && !cleared[star] {
			wormStars++
			if planets {
				pr("!!! Natural wormhole from here to %d %d %d\n", star.WormX, star.WormY, star.WormZ)
			} else if wormholes {
				pr("Wormhole #%d: from %d %d %d to %d %d %d\n", wormStars, star.X, star.Y, star.Z, star.WormX, star.WormY, star.WormZ)
				for _, end := range w.Systems {
					if end.X == star.WormX && end.Y == star.WormY && end.Z == star.WormZ {
						cleared[end] = true
						break
					}
				}
			}
		}
		if !planets {
			continue
		}

		// A home system's planets get an approximate LSN. The C engine
		// looks for the home planet in orbits 2 to n and the next system's
		// first planet (Far-Horizons#25).
		var home *model.Planet
		for i := 1; i <= len(star.Planets); i++ {
			if idx := first[star] + i; idx < len(flat) && (flat[idx].Special == 1 || flat[idx].Special == 2) {
				home = flat[idx]
				break
			}
		}
		for i, p := range star.Planets {
			switch p.Special {
			case 0:
				pr("     ")
			case 1:
				pr(" HOM ")
			case 2:
				pr(" COL ")
			}
			pr("#%d dia=%3d g=%d.%02d tc=%2d pc=%2d md=%d.%02d", i+1, p.Diameter, p.Gravity/100, p.Gravity%100,
				p.TemperatureClass, p.PressureClass, p.MiningDifficulty/100, p.MiningDifficulty%100)
			if home == nil {
				pr("  ")
			} else {
				pr("%4d ", approximateLSN(p, home))
			}
			gasList(&b, p)
			pr("\n")
		}
		pr("\n")
	}
	if wormholes {
		return b.String()
	}
	pr("\nThe galaxy has a radius of %d parsecs.\n", w.Galaxy.Radius)
	pr("It contains %d dwarf stars, %d degenerate stars, ", typeCount[dwarf], typeCount[degenerate])
	pr("%d main sequence stars,\n    and %d giant stars, ", typeCount[model.MainSequence], typeCount[model.Giant])
	pr("for a total of %d stars.\n", len(w.Systems))
	if planets {
		pr("The total number of planets in the galaxy is %d.\n", totalPlanets)
		pr("The total number of natural wormholes in the galaxy is %d.\n", wormStars/2)
		pr("The galaxy was designed for %d species.\n", w.Galaxy.DNumSpecies)
		pr("A total of %d species have been designated so far.\n\n", w.Galaxy.NumSpecies)
	}
	return b.String()
}

// ListScanned lists the star systems sp has visited, with each planet's
// life support need and sp's colonies and ships there.
// fhc: listCommand (list scanned).
func ListScanned(w *model.World, sp *model.Species) string {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	items := func(q [model.MaxItems]int) {
		for i, n := range q {
			if n > 0 {
				pr("\n\t                       %s %s %d", model.ItemAbbr[i], model.ItemName[i], n)
			}
		}
	}
	namplas := sp.Namplas[:sp.NumNamplas]
	point := func(what string, p int) {
		var colony *model.Nampla
		if p == 9999 {
			colony = namplas[0]
		} else if 0 < p && p < len(namplas) {
			colony = namplas[p]
		}
		if colony == nil {
			pr("\n\t                       %s %5d  ***internal error***", what, p)
		} else {
			pr("\n\t                       %s PL %s", what, colony.Name)
		}
	}
	home := sp.HomePlanet()
	for _, star := range w.Systems {
		if !model.ContactBit(star.VisitedBy, sp.ID-1) {
			continue
		}
		pr("System  x = %d  y = %d  z = %d\n", star.X, star.Y, star.Z)
		if star.WormHere {
			pr("\tThis star system is the terminus of a natural wormhole.\n")
		}
		if len(star.Planets) == 0 {
			pr("\tThis star is a nova remnant.\n")
			pr("\t Any planets it may have once had have been blown away.\n\n")
			continue
		}
		pr("\t#  Grav  MIDiff  LSN   Details\n")
		pr("\t-----------------------------------------------------\n")
		at := func(x, y, z int) bool { return star.X == x && star.Y == y && star.Z == z }
		for i, p := range star.Planets {
			pn := i + 1
			ls := lifeSupportNeeded(sp, home, p)
			flag := ' '
			if ls <= sp.TechLevel[model.LS] {
				flag = '*'
			}
			pr("\t%d  %d.%02d  %3d.%02d %4d%c  ", pn, p.Gravity/100, p.Gravity%100, p.MiningDifficulty/100, p.MiningDifficulty%100, ls, flag)
			for _, np := range namplas {
				if at(np.X, np.Y, np.Z) && np.PN == pn {
					pr("PL %s", np.Name)
					items(np.ItemQuantity)
				}
			}
			for _, sh := range sp.Ships[:sp.NumShips] {
				if !at(sh.X, sh.Y, sh.Z) || sh.PN != pn {
					continue
				}
				pr("\n\t                    -- %s", shipName(sh, false, false))
				items(sh.ItemQuantity)
				if sh.LoadingPoint != 0 {
					point("load  ", sh.LoadingPoint)
				}
				if sh.UnloadingPoint != 0 {
					point("unload", sh.UnloadingPoint)
				}
			}
			pr("\n")
		}
		deep := false
		for _, sh := range sp.Ships[:sp.NumShips] {
			if !at(sh.X, sh.Y, sh.Z) || sh.PN != 0 {
				continue
			}
			if !deep {
				pr("\n\tShips in deep orbit -------------------------------")
				deep = true
			}
			pr("\n\t                    -- %s", shipName(sh, false, false))
			items(sh.ItemQuantity)
		}
		pr("\n")
	}
	return b.String()
}

// Scan returns sp's scan of the sector x y z, as a SCAN order logs it.
// fhc: scanCommand.
func Scan(w *model.World, sp *model.Species, x, y, z int) string {
	return fmt.Sprintf("Scan for SP %s:\n", sp.Name) + scanReport(w, sp, x, y, z)
}

// ScanNear lists every species' populated planets and ships within radius
// parsecs of x y z.
// fhc: scanNearCommand.
func ScanNear(w *model.World, x, y, z, radius int) string {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	items := func(q [model.MaxItems]int) {
		for i, n := range q {
			if n > 0 {
				pr(", %d %s", n, model.ItemAbbr[i])
			}
		}
	}
	near := func(px, py, pz int) bool {
		dx, dy, dz := x-px, y-py, z-pz
		return dx*dx+dy*dy+dz*dz <= radius*radius
	}
	pr("Ships and populated planets within %d parsecs of %d %d %d:\n", radius, x, y, z)
	for _, sp := range speciesInOrder(w) {
		printed := false
		header := func() {
			if !printed {
				pr("  Species #%d, SP %s:\n", sp.ID, sp.Name)
				printed = true
			}
		}
		ships := sp.Ships[:sp.NumShips]
		// The C engine marks listed ships by their dest_x, which it first
		// clears for the even-numbered ships only, so an odd-numbered ship
		// with a destination is never listed (Far-Horizons#22).
		listed := make([]bool, len(ships))
		for i, sh := range ships {
			listed[i] = i%2 == 1 && sh.DestX != 0
		}
		for _, np := range sp.Namplas[:sp.NumNamplas] {
			if np.Status&model.Populated == 0 || !near(np.X, np.Y, np.Z) {
				continue
			}
			header()
			pr("    %2d %2d %2d #%d", np.X, np.Y, np.Z, np.PN)
			switch {
			case np.Status&model.HomePlanet != 0:
				pr("  Home planet")
			case np.Status&model.MiningColony != 0:
				pr("  Mining colony")
			case np.Status&model.ResortColony != 0:
				pr("  Resort colony")
			default:
				pr("  Normal colony")
			}
			pr(" PL %s, EB = %d.%d, %d Yrds", np.Name, (np.MiBase+np.MaBase)/10, (np.MiBase+np.MaBase)%10, np.Shipyards)
			items(np.ItemQuantity)
			if np.Hidden != 0 {
				pr(", HIDING!")
			}
			pr("\n")
			for i, sh := range ships {
				if listed[i] || sh.X != np.X || sh.Y != np.Y || sh.Z != np.Z || sh.PN != np.PN {
					continue
				}
				pr("                 %s", shipName(sh, false, true))
				items(sh.ItemQuantity)
				pr("\n")
				listed[i] = true
			}
		}
		for i, sh := range ships {
			if sh.PN == 99 || listed[i] || !near(sh.X, sh.Y, sh.Z) {
				continue
			}
			header()
			pr("    %2d %2d %2d", sh.X, sh.Y, sh.Z)
			pr("     %s", shipName(sh, false, true))
			items(sh.ItemQuantity)
			pr("\n")
			listed[i] = true
		}
	}
	return b.String()
}

// ScanNearSystems lists the star systems within radius parsecs of x y z,
// nearest first, with their planets.
// fhc: scanNearCommand --systems.
func ScanNearSystems(w *model.World, x, y, z, radius int) string {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	flat, first := flatPlanets(w)
	type entry struct {
		star     *model.System
		distance float64
	}
	ss := make([]entry, len(w.Systems))
	for i, s := range w.Systems {
		dx, dy, dz := x-s.X, y-s.Y, z-s.Z
		ss[i] = entry{s, math.Sqrt(float64(dx*dx + dy*dy + dz*dz))}
	}
	// The C engine's exchange sort, which is not stable: systems at the
	// same distance come out in its order.
	for i := range ss {
		for j := i + 1; j < len(ss); j++ {
			if ss[i].distance > ss[j].distance {
				ss[i], ss[j] = ss[j], ss[i]
			}
		}
	}
	pr("Systems within %d parsecs of %d %d %d:\n", radius, x, y, z)
	for _, e := range ss {
		if e.distance >= float64(radius) {
			continue
		}
		star := e.star
		pr("System  x = %3d  y = %3d  z = %3d  %s %8.2f parsecs\n", star.X, star.Y, star.Z, stellarType(star), e.distance)
		if star.WormHere {
			pr("\t*** terminus of a natural wormhole.\n")
		}
		if len(star.Planets) == 0 {
			pr("\t*** nova remnant, no planets.\n\n")
			continue
		}
		pr("\t#  Dia  Grav  TempClass  PressClass  MiningDiff\n")
		pr("\t-----------------------------------------------\n")
		for pn := range star.Planets {
			// The C engine reads each planet one record early
			// (Far-Horizons#23); before the first system's first planet
			// there is nothing, which fh shows as an empty planet.
			p := &model.Planet{}
			if idx := first[star] + pn - 1; idx >= 0 {
				p = flat[idx]
			}
			pr("\t%d  %3d  %d.%02d  %9d  %10d  %7d.%02d\n", pn+1, p.Diameter, p.Gravity/100, p.Gravity%100,
				p.TemperatureClass, p.PressureClass, p.MiningDifficulty/100, p.MiningDifficulty%100)
		}
	}
	return b.String()
}

// ShowValueNames lists the game values ShowValue knows, in fhc's spelling.
var ShowValueNames = []string{"d_num_species", "num_natural_wormholes", "num_planets", "num_species", "num_stars", "radius", "turn_number"}

// ShowValue returns one game value: the number of species the galaxy was
// designed for, of natural wormholes, planets, species or stars, the
// galaxy's radius, or the turn number. A name may use - for _.
// fhc: showCommand.
func ShowValue(w *model.World, name string) (int, error) {
	switch strings.ReplaceAll(name, "-", "_") {
	case "d_num_species":
		return w.Galaxy.DNumSpecies, nil
	case "num_natural_wormholes":
		// Each wormhole counts once, from the first of its two ends.
		linked := map[*model.System]bool{}
		n := 0
		for _, s := range w.Systems {
			if !s.WormHere || linked[s] {
				continue
			}
			n++
			for _, end := range w.Systems {
				if end.X == s.WormX && end.Y == s.WormY && end.Z == s.WormZ {
					linked[s], linked[end] = true, true
					break
				}
			}
		}
		return n, nil
	case "num_planets":
		flat, _ := flatPlanets(w)
		return len(flat), nil
	case "num_species":
		return w.Galaxy.NumSpecies, nil
	case "num_stars":
		return len(w.Systems), nil
	case "radius":
		return w.Galaxy.Radius, nil
	case "turn_number":
		return w.Galaxy.TurnNumber, nil
	}
	return 0, fmt.Errorf("unknown game value '%s'", name)
}

// starColumns returns, for each x, y column of the galaxy, the index of the
// last system in it, or -1.
func starColumns(w *model.World, diameter int) [][]int {
	col := make([][]int, diameter)
	for x := range col {
		col[x] = make([]int, diameter)
		for y := range col[x] {
			col[x][y] = -1
		}
	}
	for i, s := range w.Systems {
		col[s.X][s.Y] = i
	}
	return col
}

// ShowGalaxyASCII returns a crude map of the galaxy seen from above: H marks
// a system with an ideal home planet, C one with an ideal colony, and . any
// other system.
// fhc: showGalaxyAsciiMap.
func ShowGalaxyASCII(w *model.World) string {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	flat, first := flatPlanets(w)
	d := 2 * w.Galaxy.Radius
	col := starColumns(w, d)
	border := "+" + strings.Repeat("-", d) + "+\n"
	pr("%s", border)
	for y := d - 1; y >= 0; y-- {
		pr("|")
		for x := 0; x < d; x++ {
			si := col[x][y]
			if si == -1 {
				pr(" ")
				continue
			}
			star := w.Systems[si]
			special, pi := 0, first[star]
			for i := 0; special == 0 && i < len(star.Planets); i++ {
				special = flat[pi].Special
				pi++
			}
			switch special {
			case 0:
				pr(".")
			case 1:
				pr("H")
			case 2:
				pr("C")
			case 3:
				pr("R")
			default:
				next := 0
				if pi < len(flat) {
					next = flat[pi].Special
				}
				pr("%d", next)
			}
		}
		pr("|\n")
	}
	pr("%s", border)
	pr("    H - ideal home planet\n")
	pr("    C - ideal colony\n")
	pr("    . - all other star systems\n")
	return b.String()
}

// ShowGalaxyMap returns a printable map of the galaxy, split into pages of
// 132 columns separated by form feeds, and the number of pages. Each system
// shows its z coordinate and stellar type.
// fhc: showGalaxyMap (galaxy.map).
func ShowGalaxyMap(w *model.World) (string, int) {
	var b strings.Builder
	pr := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	d := 2 * w.Galaxy.Radius
	col := starColumns(w, d)
	const columns = 132
	xIncrement := (columns - 4) / 6 // a left margin of 4, then 6 per system
	pages := (d + xIncrement - 1) / xIncrement
	leftX := 0
	for page := 1; page <= pages; page++ {
		for y := d - 1; y >= 0; y-- {
			// Each row of systems is three lines, and the bottom row has
			// two more: a rule and the x coordinates.
			for line := 1; line <= 6; line++ {
				x := leftX
				if x == 0 && page == 1 {
					switch {
					case line == 1:
						pr("   -")
					case line == 2:
						pr("   |")
					case line == 3:
						pr("%2d |", y)
					case line == 5 && y == 0:
						pr(" Y -")
					case line == 6 && y == 0:
						pr("  X ")
					}
				}
				for n := 1; n <= xIncrement && x != d; n++ {
					si := col[x][y]
					switch {
					case line == 1:
						pr("------")
					case line == 2 && si >= 0:
						if z := w.Systems[si].Z; z < 10 {
							pr("%3d  |", z)
						} else {
							pr("%4d |", z)
						}
					case line == 3 && si >= 0:
						pr(" %s |", stellarType(w.Systems[si]))
					case (line == 2 || line == 3) && si < 0:
						pr("     |")
					case line == 5 && y == 0:
						pr("------")
					case line == 6 && y == 0:
						pr("  %2d  ", x)
					}
					x++
				}
				if line < 4 || (line == 5 && y == 0) {
					pr("\n")
				}
			}
		}
		pr("\n\f")
		leftX += xIncrement
	}
	return b.String(), pages
}
