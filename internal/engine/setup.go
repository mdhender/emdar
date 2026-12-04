package engine

// Game setup: the galaxy, the home system templates, and the species. Each
// step draws its random numbers from a generator freshly seeded with the
// engine's seed, as each fhc `create` command reseeds from FH_SEED, so for
// the same seed fh creates the same galaxy, templates and species as fhc.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mdhender/emdar/internal/config"
	"github.com/mdhender/emdar/internal/engine/rng"
	"github.com/mdhender/emdar/internal/model"
)

// Galaxy limits.
const (
	MinGalaxySpecies = 1
	MaxGalaxySpecies = model.MaxSpecies
	MinGalaxyStars   = 12
	MaxGalaxyStars   = 1000
	MinGalaxyRadius  = 6
	MaxGalaxyRadius  = 50
)

// A standard game has 15 species and 90 stars in a galaxy with a radius of
// 20 parsecs; SuggestGalaxy scales from it.
const (
	standardSpecies = 15
	standardStars   = 90
	standardRadius  = 20
)

// Home system templates have 3 to 9 planets.
const (
	minTemplatePlanets = 3
	maxTemplatePlanets = 9
)

// dice rolls numbers from 1 to max, as the C engine's rnd does.
type dice struct{ r rng.Scoped }

func (d dice) roll(max int) int { return d.r.Intn(max) + 1 }

// newDice returns dice seeded with the engine's seed.
func (e *Engine) newDice() dice { return dice{rng.NewAlgorithmM(e.seed)} }

// GalaxyOptions describes the galaxy CreateGalaxy makes. Zero Stars or
// Radius means the value SuggestGalaxy picks.
type GalaxyOptions struct {
	Species     int
	Stars       int
	Radius      int
	LessCrowded bool // when suggesting, 50% more stars
}

// SuggestGalaxy fills in the number of stars and the radius a galaxy for
// o.Species species needs: always when all is set, otherwise only where
// they are zero.
func SuggestGalaxy(o GalaxyOptions, all bool) (GalaxyOptions, error) {
	if o.Species < MinGalaxySpecies || o.Species > MaxGalaxySpecies {
		return o, fmt.Errorf("species must be between %d and %d", MinGalaxySpecies, MaxGalaxySpecies)
	}
	if o.Stars == 0 || all {
		if o.LessCrowded {
			o.Stars = (3 * o.Species * standardStars) / (2 * standardSpecies)
		} else {
			o.Stars = (o.Species * standardStars) / standardSpecies
		}
		if o.Stars > MaxGalaxyStars {
			return o, fmt.Errorf("calculation results in a number greater than %d stars", MaxGalaxyStars)
		}
	}
	if o.Radius == 0 || all {
		minVolume := o.Stars * standardRadius * standardRadius * standardRadius / standardStars
		for o.Radius = MinGalaxyRadius; o.Radius*o.Radius*o.Radius < minVolume; o.Radius++ {
		}
		if o.Radius > MaxGalaxyRadius {
			return o, fmt.Errorf("calculation results in a radius greater than %d parsecs", MaxGalaxyRadius)
		}
	}
	return o, nil
}

// ValidateGalaxyOptions fills in zero Stars or Radius via SuggestGalaxy and
// checks that species, stars, radius and star density are within the engine's
// limits.
func ValidateGalaxyOptions(o GalaxyOptions) (GalaxyOptions, error) {
	o, err := SuggestGalaxy(o, false)
	if err != nil {
		return o, err
	}
	if err := checkGalaxyBounds(o.Radius, o.Stars, o.Species); err != nil {
		return o, err
	}
	return o, nil
}

// GenerateGalaxy generates a galaxy for seed and o without saving it to any
// store (#86). Zero Stars or Radius are filled in by SuggestGalaxy, and the
// result is identical to what Engine.WithSeed(seed).CreateGalaxy saves.
func GenerateGalaxy(seed uint64, o GalaxyOptions) (*model.World, error) {
	o, err := SuggestGalaxy(o, false)
	if err != nil {
		return nil, err
	}
	return generateGalaxy(dice{rng.NewAlgorithmM(seed)}, o.Radius, o.Stars, o.Species)
}

// CreateGalaxy creates a new galaxy, replacing any game state in the store,
// and returns it.
func (e *Engine) CreateGalaxy(ctx context.Context, o GalaxyOptions) (*model.World, error) {
	w, err := GenerateGalaxy(e.seed, o)
	if err != nil {
		return nil, err
	}
	if err := e.IngestWorld(ctx, w); err != nil {
		return nil, err
	}
	return w, nil
}

// checkGalaxyBounds checks the galaxy's radius, star count, species count
// and star density against the engine's limits.
func checkGalaxyBounds(radius, numStars, numSpecies int) error {
	switch {
	case radius < MinGalaxyRadius || radius > MaxGalaxyRadius:
		return fmt.Errorf("galaxy must have a radius between %d and %d parsecs", MinGalaxyRadius, MaxGalaxyRadius)
	case numStars < MinGalaxyStars || numStars > MaxGalaxyStars:
		return fmt.Errorf("galaxy must have between %d and %d star systems", MinGalaxyStars, MaxGalaxyStars)
	case numSpecies < MinGalaxySpecies || numSpecies > MaxGalaxySpecies:
		return fmt.Errorf("galaxy must have between %d and %d species", MinGalaxySpecies, MaxGalaxySpecies)
	}
	// The chance of a star at a point is the galaxy's volume in cubic
	// parsecs over the number of stars.
	volume := (4 * 314 * radius * radius * radius) / 300
	switch chance := volume / numStars; {
	case chance < 50:
		return fmt.Errorf("galactic radius is too small for %d stars", numStars)
	case chance > 3200:
		return fmt.Errorf("galactic radius is too large for %d stars", numStars)
	}
	return nil
}

// generateGalaxy places the stars at random within the galaxy's sphere, at
// most one per x,y column, gives each its planets, and joins some pairs of
// stars at least 20 parsecs apart by natural wormholes.
// fhc: createGalaxy.
func generateGalaxy(d dice, radius, numStars, numSpecies int) (*model.World, error) {
	if err := checkGalaxyBounds(radius, numStars, numSpecies); err != nil {
		return nil, err
	}
	diameter := 2 * radius

	// starZ[x][y] is the z of the star in column x,y, or -1.
	starZ := make([][]int, diameter)
	for x := range starZ {
		starZ[x] = make([]int, diameter)
		for y := range starZ[x] {
			starZ[x][y] = -1
		}
	}
	for placed := 0; placed < numStars; {
		x, y, z := d.roll(diameter)-1, d.roll(diameter)-1, d.roll(diameter)-1
		rx, ry, rz := x-radius, y-radius, z-radius
		if rx*rx+ry*ry+rz*rz < radius*radius && starZ[x][y] == -1 {
			starZ[x][y] = z
			placed++
		}
	}

	w := &model.World{Galaxy: model.Galaxy{DNumSpecies: numSpecies, Radius: radius}}
	for x := 0; x < diameter; x++ {
		for y := 0; y < diameter; y++ {
			if starZ[x][y] == -1 {
				continue
			}
			star := &model.System{X: x, Y: y, Z: starZ[x][y]}
			// Main sequence stars are the most common; color and size are
			// uniform.
			star.Type = d.roll(model.Giant + 6)
			if star.Type > model.Giant {
				star.Type = model.MainSequence
			}
			star.Color = d.roll(model.Red)
			star.Size = d.roll(10) - 1
			// Bigger (bluer) stars roll bigger dice for their planets, and
			// giants roll more of them.
			die := model.Red + 2 - star.Color
			rolls := star.Type
			if rolls > 2 {
				rolls--
			}
			n := -2
			for i := 1; i <= rolls; i++ {
				n += d.roll(die)
			}
			for n > 9 {
				n -= d.roll(3)
			}
			n = max(n, 1)
			planets, _ := generatePlanets(d, n, false, false)
			addPlanets(star, planets)
			w.Systems = append(w.Systems, star)
		}
	}

	for _, star := range w.Systems {
		if d.roll(100) < 92 || star.HomeSystem || star.WormHere {
			continue
		}
		var end *model.System
		for end == nil {
			s := w.Systems[d.roll(len(w.Systems))-1]
			if s != star && !s.HomeSystem && !s.WormHere {
				end = s
			}
		}
		dx, dy, dz := star.X-end.X, star.Y-end.Y, star.Z-end.Z
		if dx*dx+dy*dy+dz*dz < 400 {
			continue
		}
		star.WormHere, star.WormX, star.WormY, star.WormZ = true, end.X, end.Y, end.Z
		end.WormHere, end.WormX, end.WormY, end.WormZ = true, star.X, star.Y, star.Z
	}
	return w, nil
}

// addPlanets makes planets the planets of star, in orbit order.
func addPlanets(star *model.System, planets []*model.Planet) {
	for i, p := range planets {
		p.System = star
		p.Orbit = i + 1
	}
	star.Planets = planets
}

// Diameters (thousands of km) and temperature classes of the planets of
// Earth's solar system, which generatePlanets starts from; index 5 is the
// asteroid belt.
var (
	startDiameter  = [10]int{0, 5, 12, 13, 7, 20, 143, 121, 51, 49}
	startTempClass = [10]int{0, 29, 27, 11, 9, 8, 6, 5, 5, 3}
)

// generatePlanets returns the planets of a new star system, innermost
// first. With earthLike, the first planet cold enough becomes an
// Earth-like candidate home planet (Special 1); with easierMining, mining
// difficulties run lower. potentialHome reports whether the system has a
// candidate home planet and passes the test of a good home system.
// fhc: generate_planets.
func generatePlanets(d dice, numPlanets int, earthLike, easierMining bool) (planets []*model.Planet, potentialHome bool) {
	// The working arrays are indexed by planet number from 1, and the gas
	// arrays by gas slot from 1, as in the C engine.
	var diameter, grav, miningDifficulty, pressureClass, special, tempClass [10]int
	var gas, gasPercent [10][5]int

	// fluctuate adds or subtracts rolls of die to v, n times.
	fluctuate := func(v, die, n int) int {
		for i := 1; i <= n; i++ {
			roll := d.roll(die)
			if d.roll(100) > 50 {
				v += roll
			} else {
				v -= roll
			}
		}
		return v
	}

	makeEarth := earthLike
	for pn := 1; pn <= numPlanets; pn++ {
		base := (9 * pn) / numPlanets
		if numPlanets <= 3 {
			base = 2*pn + 1 // nudge towards the Earth-like zone
		}
		dia := fluctuate(startDiameter[base], max(startDiameter[base]/4, 2), 4)
		for dia < 3 {
			dia += d.roll(4)
		}
		diameter[pn] = dia
		gasGiant := dia > 40

		// Density, times 100: 0.60 to 1.70 for gas giants, 3.70 to 5.70 for
		// the others. Gravity is proportional to density times diameter,
		// 100 for Earth.
		var density int
		if gasGiant {
			density = 58 + d.roll(56) + d.roll(56)
		} else {
			density = 368 + d.roll(101) + d.roll(101)
		}
		g := (density * dia) / 72
		grav[pn] = g

		tc := startTempClass[base]
		tc = fluctuate(tc, max(tc/4, 2), d.roll(3)+d.roll(3)+d.roll(3))
		if gasGiant {
			for tc < 3 {
				tc += d.roll(2)
			}
			for tc > 7 {
				tc -= d.roll(2)
			}
		} else {
			for tc < 1 {
				tc += d.roll(3)
			}
			for tc > 30 {
				tc -= d.roll(3)
			}
		}
		// Inner planets of systems with fewer than four planets warm up,
		// and no planet is warmer than the one inside it.
		if numPlanets < 4 && pn < 3 {
			for tc < 12 {
				tc += d.roll(4)
			}
		}
		if pn > 1 && tempClass[pn-1] < tc {
			tc = tempClass[pn-1]
		}
		tempClass[pn] = tc

		if makeEarth && tc <= 11 {
			makeEarth = false
			gas[pn][3], gasPercent[pn][3] = 0, 0
			gas[pn][4], gasPercent[pn][4] = 0, 0
			diameter[pn] = 11 + d.roll(3)
			grav[pn] = 93 + d.roll(11) + d.roll(11) + d.roll(5)
			tempClass[pn] = 9 + d.roll(3)
			pressureClass[pn] = 8 + d.roll(3)
			miningDifficulty[pn] = 208 + d.roll(11) + d.roll(11)
			special[pn] = 1

			// Maybe ammonia, then nitrogen's slot, maybe carbon dioxide,
			// then oxygen; nitrogen gets the rest.
			i, total := 1, 0
			if d.roll(3) == 1 {
				pct := d.roll(30)
				gas[pn][i], gasPercent[pn][i] = model.NH3, pct
				total += pct
				i++
			}
			nitro := i
			i++
			if d.roll(3) == 1 {
				pct := d.roll(30)
				gas[pn][i], gasPercent[pn][i] = model.CO2, pct
				total += pct
				i++
			}
			pct := d.roll(20) + 10
			gas[pn][i], gasPercent[pn][i] = model.O2, pct
			total += pct
			gas[pn][nitro], gasPercent[pn][nitro] = model.N2, 100-total
			continue
		}

		// Pressure class follows gravity. Light planets, and planets too
		// hot or too cold, have no atmosphere.
		pc := g / 10
		pc = fluctuate(pc, max(pc/4, 2), d.roll(3)+d.roll(3)+d.roll(3))
		if gasGiant {
			for pc < 11 {
				pc += d.roll(3)
			}
			for pc > 29 {
				pc -= d.roll(3)
			}
		} else {
			for pc < 0 {
				pc += d.roll(3)
			}
			for pc > 12 {
				pc -= d.roll(3)
			}
		}
		if g < 10 || tc < 2 || tc > 27 {
			pc = 0
		}
		pressureClass[pn] = pc

		for i := 1; i <= 4; i++ {
			gas[pn][i], gasPercent[pn][i] = 0, 0
		}
		if pc != 0 {
			// The temperature class picks the first of five candidate
			// gases.
			first := min(max(100*tc/225, 1), 9)
			wanted := (d.roll(4) + d.roll(4)) / 2
			found, quantity := 0, 0
			for found == 0 {
				for i := first; i <= first+4 && wanted != found; i++ {
					if i == model.HE {
						if d.roll(3) > 1 || tc > 5 {
							continue // not too many helium planets, and never hot ones
						}
						found++
						gas[pn][found], gasPercent[pn][found] = model.HE, d.roll(20)
					} else {
						if d.roll(3) == 3 {
							continue
						}
						found++
						gas[pn][found] = i
						if i == model.O2 {
							gasPercent[pn][found] = d.roll(50) // oxygen is self-limiting
						} else {
							gasPercent[pn][found] = d.roll(100)
						}
					}
					quantity += gasPercent[pn][found]
				}
			}
			total := 0
			for i := 1; i <= found; i++ {
				gasPercent[pn][i] = 100 * gasPercent[pn][i] / quantity
				total += gasPercent[pn][i]
			}
			gasPercent[pn][1] += 100 - total
		}

		// Mining difficulty, times 100, grows with the diameter: 0.80 to
		// 10.00, or 0.30 to 10.00 with easier mining.
		md := 0
		if !easierMining {
			for md < 40 || md > 500 {
				md = (d.roll(3)+d.roll(3)+d.roll(3)-d.roll(4))*d.roll(dia) + d.roll(30) + d.roll(30)
			}
			md = md * 11 / 5
		} else {
			for md < 30 || md > 1000 {
				md = (d.roll(3)+d.roll(3)+d.roll(3)-d.roll(4))*d.roll(dia) + d.roll(20) + d.roll(20)
			}
		}
		miningDifficulty[pn] = md
	}

	var home *model.Planet
	for pn := 1; pn <= numPlanets; pn++ {
		p := &model.Planet{
			Diameter: diameter[pn], Gravity: grav[pn], MiningDifficulty: miningDifficulty[pn],
			TemperatureClass: tempClass[pn], PressureClass: pressureClass[pn], Special: special[pn],
		}
		for n := 0; n < 4; n++ {
			p.Gas[n], p.GasPercent[n] = gas[pn][n+1], gasPercent[pn][n+1]
		}
		if special[pn] == 1 {
			home = p
		}
		planets = append(planets, p)
	}

	// A good home system offers about as much as a standard one.
	if home != nil {
		potential := 0
		for _, p := range planets {
			potential += 20000 / ((3 + approximateLSN(p, home)) * (50 + p.MiningDifficulty))
		}
		potentialHome = potential > 53 && potential < 57
	}
	return planets, potentialHome
}

// approximateLSN returns roughly the life support level a species from home
// needs on p, assuming it breathes oxygen and every gas not on home is
// poisonous to it.
// fhc: LSN.
func approximateLSN(p, home *model.Planet) int {
	ls := 2*abs(p.TemperatureClass-home.TemperatureClass) + 2*abs(p.PressureClass-home.PressureClass)
	ls += 2 // for oxygen, unless the planet has it
	for _, g := range p.Gas {
		if g == 0 {
			continue
		}
		if g == model.O2 {
			ls -= 2
		}
		poison := true
		for _, hg := range home.Gas {
			if g == hg {
				poison = false
				break
			}
		}
		if poison {
			ls += 2
		}
	}
	return ls
}

// CreateHomeSystemTemplates creates the home system templates, one for each
// number of planets from 3 to 9, and saves them with the game. Each is a
// system with an Earth-like planet that passes the test of a good home
// system.
// fhc: createHomeSystemTemplates.
func (e *Engine) CreateHomeSystemTemplates(ctx context.Context) error {
	w, err := e.LoadWorld(ctx)
	if err != nil {
		return err
	}
	if len(w.Systems) == 0 {
		return errors.New("the game has no galaxy; create it first")
	}
	d := e.newDice()
	w.HomeSystemTemplates = map[int][]*model.Planet{}
	for n := minTemplatePlanets; n <= maxTemplatePlanets; n++ {
		for {
			planets, ok := generatePlanets(d, n, true, true)
			if ok {
				for i, p := range planets {
					p.Orbit = i + 1
				}
				w.HomeSystemTemplates[n] = planets
				break
			}
		}
	}
	return e.IngestWorld(ctx, w)
}

// CreateSpecies adds the configured species to the game, each with a home
// planet in a home system at least radius parsecs from every other one. It
// returns the new species.
// fhc: createSpeciesCommand.
func (e *Engine) CreateSpecies(ctx context.Context, cfgs []*config.SpeciesConfig, radius int) ([]*model.Species, error) {
	if len(cfgs) == 0 {
		return nil, errors.New("no species in config file")
	}
	w, err := e.LoadWorld(ctx)
	if err != nil {
		return nil, err
	}
	if len(w.Systems) == 0 {
		return nil, errors.New("the game has no galaxy; create it first")
	}
	if radius < 1 || radius > w.Galaxy.Radius/2 {
		return nil, fmt.Errorf("radius must be between 1 and %d for this galaxy", w.Galaxy.Radius/2)
	}
	d := e.newDice()
	var created []*model.Species
	for _, c := range cfgs {
		sp, err := createSpecies(d, w, c, radius)
		if err != nil {
			return nil, err
		}
		created = append(created, sp)
	}
	if err := e.IngestWorld(ctx, w); err != nil {
		return nil, err
	}
	return created, nil
}

// checkName returns an error unless name, the species' what, is 5 to 31
// characters long.
func checkName(what, name string) error {
	switch {
	case name == "":
		return fmt.Errorf("section missing species %s", what)
	case len(name) < 5:
		return fmt.Errorf("species %s '%s' must be at least 5 characters long", what, name)
	case len(name) > 31:
		return fmt.Errorf("species %s '%s' must be less than 32 characters long", what, name)
	}
	return nil
}

// createSpecies adds one species to w.
func createSpecies(d dice, w *model.World, c *config.SpeciesConfig, radius int) (*model.Species, error) {
	number := w.Galaxy.NumSpecies + 1
	if number > w.Galaxy.DNumSpecies {
		return nil, fmt.Errorf("galaxy limit is %d species", w.Galaxy.DNumSpecies)
	}
	if err := checkName("name", c.Name); err != nil {
		return nil, err
	}
	for _, other := range w.Species {
		if strings.EqualFold(c.Name, other.Name) {
			return nil, fmt.Errorf("species name '%s' is not unique", c.Name)
		}
	}
	for _, n := range []struct{ what, name string }{{"govtname", c.GovtName}, {"govttype", c.GovtType}, {"homeworld", c.Homeworld}} {
		if err := checkName(n.what, n.name); err != nil {
			return nil, err
		}
	}
	if c.BI+c.GV+c.LS+c.ML > 15 {
		return nil, errors.New("species tech levels must sum to less than 16")
	}

	x := c.Experimental
	sp := &model.Species{ID: number, Name: c.Name, GovtName: c.GovtName, GovtType: c.GovtType}
	sp.TechLevel[model.MA] = max(10, x.TechMA)
	sp.TechLevel[model.MI] = max(10, x.TechMI)
	sp.TechLevel[model.ML] = max(c.ML, x.TechML)
	sp.TechLevel[model.GV] = max(c.GV, x.TechGV)
	sp.TechLevel[model.LS] = max(c.LS, x.TechLS)
	sp.TechLevel[model.BI] = max(c.BI, x.TechBI)
	sp.TechKnowledge = sp.TechLevel
	sp.InitTechLevel = sp.TechLevel
	sp.EconUnits = max(0, x.EconUnits)
	sp.RequiredGas = model.O2

	// The candidate home systems are the unclaimed ones with a home planet
	// (one entry per home planet); with none, a new one is made.
	var candidates []*model.System
	for _, star := range w.Systems {
		for _, p := range star.Planets {
			if p.Special != model.HomePlanet {
				continue
			}
			claimed := false
			for _, other := range w.Species {
				if other.X == star.X && other.Y == star.Y && other.Z == star.Z {
					claimed = true
					break
				}
			}
			if !claimed {
				candidates = append(candidates, star)
			}
		}
	}
	if len(candidates) == 0 {
		star := findHomeSystemCandidate(d, w, radius)
		if star == nil {
			return nil, fmt.Errorf("no systems meet the criteria for radius of %d", radius)
		}
		if err := makeHomeSystem(d, w, star); err != nil {
			return nil, err
		}
		candidates = append(candidates, star)
	}
	home := candidates[d.roll(len(candidates))-1]
	var homePlanet *model.Planet
	for _, p := range home.Planets {
		if p.Special == model.HomePlanet {
			homePlanet = p
			break
		}
	}
	sp.X, sp.Y, sp.Z, sp.PN = home.X, home.Y, home.Z, homePlanet.Orbit

	if x.MakeBridges {
		// Every earlier species' home system gets a wormhole to this one,
		// and this one gets a wormhole to the last of them.
		var alienHome *model.System
		for _, alien := range w.Species {
			alienHome = alien.HomePlanet().System
			alienHome.WormHere, alienHome.WormX, alienHome.WormY, alienHome.WormZ = true, home.X, home.Y, home.Z
		}
		if alienHome != nil {
			home.WormHere, home.WormX, home.WormY, home.WormZ = true, alienHome.X, alienHome.Y, alienHome.Z
		}
	}

	np := &model.Nampla{
		Name: c.Homeworld, X: home.X, Y: home.Y, Z: home.Z, PN: homePlanet.Orbit,
		Status: model.HomePlanet | model.Populated, PopUnits: model.HomePlanetPopulation,
		Shipyards: max(1, x.ShipYards), Planet: homePlanet,
	}
	sp.Namplas = []*model.Nampla{np}
	sp.NumNamplas = 1

	// The home planet's gases are required (oxygen) or neutral, as are
	// helium and water; more neutral gases are drawn until there are seven
	// good gases. The rest are poisonous.
	var good [14]bool
	numGood := 0
	foundOxygen := false
	for i := 0; i < 4; i++ {
		if homePlanet.Gas[i] == model.O2 {
			foundOxygen = true
			sp.RequiredGasMin = max(homePlanet.GasPercent[i]/2, 1)
			sp.RequiredGasMax = 2 * homePlanet.GasPercent[i]
			if sp.RequiredGasMax < 20 {
				sp.RequiredGasMax += 20
			} else if sp.RequiredGasMax > 100 {
				sp.RequiredGasMax = 100
			}
		}
		if homePlanet.Gas[i] > 0 {
			good[homePlanet.Gas[i]] = true
			numGood++
		}
	}
	if !foundOxygen {
		return nil, fmt.Errorf("internal error: home planet at %d %d %d #%d has no %s", home.X, home.Y, home.Z, homePlanet.Orbit, model.GasString[model.O2])
	}
	for _, g := range []int{model.HE, model.H2O} {
		if !good[g] {
			good[g] = true
			numGood++
		}
	}
	// The C loop draws a gas before it first checks the count.
	roll := d.roll(13)
	for numGood < 7 {
		if !good[roll] {
			good[roll] = true
			numGood++
		}
		roll = d.roll(13)
	}
	neutral, poison := 0, 0
	for g := 1; g < 14; g++ {
		switch {
		case good[g] && g != model.O2:
			sp.NeutralGas[neutral] = g
			neutral++
		case !good[g]:
			sp.PoisonGas[poison] = g
			poison++
		}
	}

	// Mining and manufacturing capacity start at 25 times the sum of the
	// MI and MA tech levels, plus a little; the bases follow from them.
	base := sp.TechLevel[model.MI] + sp.TechLevel[model.MA]
	base = 25*base + d.roll(base) + d.roll(base) + d.roll(base)
	np.MiBase = max(homePlanet.MiningDifficulty*base/(10*sp.TechLevel[model.MI]), x.MIBase)
	np.MaBase = max(10*base/sp.TechLevel[model.MA], x.MABase)

	w.Galaxy.NumSpecies++
	model.SetSpeciesBit(&home.VisitedBy, number)
	home.RecordScan(number, w.Galaxy.TurnNumber)
	w.Species = append(w.Species, sp)

	// The first turn's log starts with a scan of the home system.
	sp.Logf("\nScan of home star system for SP %s:\n\n", sp.Name)
	ev := recordSystemScan(w, number, w.Galaxy.TurnNumber, home)
	sp.Log = append(sp.Log, scanReportFromEvent(home, sp, ev)...)
	return sp, nil
}

// findHomeSystemCandidate returns a random system with at least three
// planets, no home planet and no wormhole, more than radius parsecs from
// every home system, or nil if there is none.
func findHomeSystemCandidate(d dice, w *model.World, radius int) *model.System {
	var candidates []*model.System
	for _, s := range w.Systems {
		if len(s.Planets) >= 3 && !s.HomeSystem && !s.WormHere {
			candidates = append(candidates, s)
		}
	}
	// Fisher-Yates shuffle, from the end.
	for i := len(candidates) - 1; i > 0; i-- {
		j := d.roll(i+1) - 1
		candidates[i], candidates[j] = candidates[j], candidates[i]
	}
	for _, s := range candidates {
		if !hasHomeSystemNeighbor(w, s, radius) {
			return s
		}
	}
	return nil
}

// hasHomeSystemNeighbor reports whether a home system is within radius
// parsecs of star.
func hasHomeSystemNeighbor(w *model.World, star *model.System, radius int) bool {
	for _, s := range w.Systems {
		if !s.HomeSystem {
			continue
		}
		dx, dy, dz := star.X-s.X, star.Y-s.Y, star.Z-s.Z
		if dx*dx+dy*dy+dz*dz <= radius*radius {
			return true
		}
	}
	return false
}

// makeHomeSystem replaces the planets of star with a slightly varied copy
// of the home system template with the same number of planets.
// fhc: changeSystemToHomeSystem.
func makeHomeSystem(d dice, w *model.World, star *model.System) error {
	template, ok := w.HomeSystemTemplates[len(star.Planets)]
	if !ok {
		return fmt.Errorf("the game has no home system template with %d planets; create the templates first", len(star.Planets))
	}
	for i, t := range template {
		v := *t
		// Values above the middle of their range move down, others up.
		vary := func(val, middle, die, offset int) int {
			if val > middle {
				return val - (d.roll(die) - offset)
			} else if val > 0 {
				return val + (d.roll(die) - offset)
			}
			return val
		}
		v.TemperatureClass = vary(v.TemperatureClass, 12, 3, 1)
		v.PressureClass = vary(v.PressureClass, 12, 3, 1)
		if v.Gas[2] > 0 {
			roll := d.roll(25) + 10
			if v.GasPercent[2] > 50 {
				v.GasPercent[1] += roll
				v.GasPercent[2] -= roll
			} else if v.GasPercent[1] > 50 {
				v.GasPercent[1] -= roll
				v.GasPercent[2] += roll
			}
		}
		v.Diameter = vary(v.Diameter, 12, 3, 1)
		v.Gravity = vary(v.Gravity, 100, 10, 0)
		v.MiningDifficulty = vary(v.MiningDifficulty, 100, 10, 0)

		p := star.Planets[i]
		p.TemperatureClass, p.PressureClass, p.Special = v.TemperatureClass, v.PressureClass, v.Special
		p.Gas, p.GasPercent = v.Gas, v.GasPercent
		p.Diameter, p.Gravity, p.MiningDifficulty = v.Diameter, v.Gravity, v.MiningDifficulty
		p.EconEfficiency, p.MdIncrease, p.Message = v.EconEfficiency, v.MdIncrease, v.Message
	}
	star.HomeSystem = true
	return nil
}
