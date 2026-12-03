package behaviour_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/engine/orders"
	"github.com/mdhender/emdar/internal/model"
)

// A rule is one dice-free rule of the game, checked against fh's state at
// one step of one game. The rules live in the table in expect_test.go.
type rule struct {
	// covers names the order command (upper case, as players write it) or
	// the phase the rule is about.
	covers string
	// what says the rule in words.
	what string
	// at is the step: "<game>/t<K> <phase>", the state after that phase.
	at string
	// query names the value to read; see value.
	query string
	// want is the value after the phase, or with a leading + or -, the
	// change during the phase. A query of a log wants text the phase
	// appended to it.
	want string
}

// TestRules plays every game through fh and checks each rule at its step,
// along with the invariants after every phase.
func TestRules(t *testing.T) {
	byStep := map[string][]rule{}
	for _, r := range rules {
		byStep[r.at] = append(byStep[r.at], r)
	}
	for _, g := range allGames(t) {
		t.Run(g.Name, func(t *testing.T) {
			play(t, g, func(s step) {
				at := fmt.Sprintf("%s/t%d %s", s.game, s.turn, s.phase)
				for _, r := range byStep[at] {
					if msg := r.check(s); msg != "" {
						t.Errorf("%s: %s (%s): %s", at, r.covers, r.what, msg)
					}
				}
				delete(byStep, at)
			})
		})
	}
	for at := range byStep {
		t.Errorf("no game has the step %q", at)
	}
}

// check returns what is wrong with the rule at step s, or "".
func (r rule) check(s step) string {
	after, err := value(s.after, r.query)
	if err != nil {
		return err.Error()
	}
	if strings.HasSuffix(r.query, "/ log") {
		before, _ := value(s.before, r.query)
		added := strings.TrimPrefix(after, before)
		if !strings.Contains(added, r.want) {
			return fmt.Sprintf("%s: the log gained %q, want it to contain %q", r.query, added, r.want)
		}
		return ""
	}
	if r.want != "" && (r.want[0] == '+' || r.want[0] == '-') {
		before, err := value(s.before, r.query)
		if err != nil {
			return "before: " + err.Error()
		}
		a, errA := strconv.Atoi(after)
		b, errB := strconv.Atoi(before)
		want, errW := strconv.Atoi(r.want)
		if errA != nil || errB != nil || errW != nil {
			return fmt.Sprintf("%s: cannot take the change from %q to %q as %s", r.query, before, after, r.want)
		}
		if a-b != want {
			return fmt.Sprintf("%s went from %d to %d (%+d), want %s", r.query, b, a, a-b, r.want)
		}
		return ""
	}
	if after != r.want {
		return fmt.Sprintf("%s = %q, want %q", r.query, after, r.want)
	}
	return ""
}

// value reads the value a query names from w. A query is a list of parts
// separated by " / ":
//
//	SP <n> / <field>                    a species
//	SP <n> / PL <name> / <field>        one of its colonies
//	SP <n> / SH <name> / <field>        one of its ships
//	SYSTEM <x> <y> <z> / visited <n>    whether species n visited a star
//	PLANET <x> <y> <z> <pn> / <field>   a planet
//	TRANSACTIONS / <type>               the number of transactions of a type
//
// A species field is eu, ships or colonies (live ones), auto (whether it
// asked for automatic orders), locations (the sectors the locations index
// lists it in), log, or a tech (MI MA ML GV LS BI) followed by level,
// knowledge or xp, or contact, ally or enemy followed by a species number
// (yes or no). A colony or ship field
// is exists (yes or no), an item abbreviation (its quantity), or one of the
// fields colonyField and shipField list. A planet field is temp,
// pressure, md (mining difficulty × 100) or a gas symbol (its percent).
func value(w *model.World, query string) (string, error) {
	parts := strings.Split(query, " / ")
	head := strings.Fields(parts[0])
	bad := fmt.Errorf("bad query %q", query)
	switch {
	case len(head) == 2 && head[0] == "SP" && len(parts) >= 2:
		n, _ := strconv.Atoi(head[1])
		sp := w.SpeciesByNumber(n)
		if sp == nil {
			return "", fmt.Errorf("%s: no species %d", query, n)
		}
		if len(parts) == 3 && strings.HasPrefix(parts[1], "PL ") {
			return colonyField(sp, strings.TrimPrefix(parts[1], "PL "), parts[2])
		}
		if len(parts) == 3 && strings.HasPrefix(parts[1], "SH ") {
			return shipField(sp, strings.TrimPrefix(parts[1], "SH "), parts[2])
		}
		if len(parts) == 2 && parts[1] == "locations" {
			var locs []string
			for _, l := range w.Locations {
				if l.S == n {
					locs = append(locs, fmt.Sprintf("%d %d %d", l.X, l.Y, l.Z))
				}
			}
			return strings.Join(locs, ", "), nil
		}
		if len(parts) == 2 {
			return speciesField(sp, parts[1])
		}
	case len(head) == 4 && head[0] == "SYSTEM" && len(parts) == 2:
		f := strings.Fields(parts[1])
		sys := systemAt(w, head[1], head[2], head[3])
		if sys == nil || len(f) != 2 || f[0] != "visited" {
			return "", bad
		}
		n, _ := strconv.Atoi(f[1])
		return yesNo(model.ContactBit(sys.VisitedBy, n-1)), nil
	case len(head) == 5 && head[0] == "PLANET" && len(parts) == 2:
		sys := systemAt(w, head[1], head[2], head[3])
		pn, _ := strconv.Atoi(head[4])
		if sys == nil || pn < 1 || pn > len(sys.Planets) {
			return "", bad
		}
		return planetField(sys.Planets[pn-1], parts[1])
	case len(head) == 1 && head[0] == "TRANSACTIONS" && len(parts) == 2:
		typ, ok := transactionTypes[parts[1]]
		if !ok {
			return "", bad
		}
		n := 0
		for _, tr := range w.Transactions {
			if tr.Type == typ {
				n++
			}
		}
		return strconv.Itoa(n), nil
	}
	return "", bad
}

// transactionTypes names the interspecies transaction types a query counts.
var transactionTypes = map[string]int{
	"eu transfer": model.EUTransfer, "message": model.MessageToSpecies,
	"siege": model.BesiegePlanet, "mishap": model.ShipMishap,
	"construction": model.InterspeciesConstruction, "telescope": model.TelescopeDetection,
	"knowledge": model.KnowledgeTransfer, "landing request": model.LandingRequest,
	"looting": model.LootingEUTransfer, "alien portal": model.AlienJumpPortalUsage,
}

// systemAt returns the star at the given coordinates, or nil.
func systemAt(w *model.World, xs, ys, zs string) *model.System {
	x, _ := strconv.Atoi(xs)
	y, _ := strconv.Atoi(ys)
	z, _ := strconv.Atoi(zs)
	for _, s := range w.Systems {
		if s.X == x && s.Y == y && s.Z == z {
			return s
		}
	}
	return nil
}

// techIndex maps a tech abbreviation to its index.
var techIndex = map[string]int{"MI": model.MI, "MA": model.MA, "ML": model.ML, "GV": model.GV, "LS": model.LS, "BI": model.BI}

// speciesField reads a field of a species.
func speciesField(sp *model.Species, field string) (string, error) {
	f := strings.Fields(field)
	switch {
	case field == "eu":
		return strconv.Itoa(sp.EconUnits), nil
	case field == "log":
		return string(sp.Log), nil
	case field == "auto":
		return yesNo(sp.AutoOrders), nil
	case field == "ships":
		n := 0
		for _, sh := range sp.Ships {
			if sh.PN != 99 {
				n++
			}
		}
		return strconv.Itoa(n), nil
	case field == "colonies":
		n := 0
		for _, np := range sp.Namplas {
			if np.PN != 99 {
				n++
			}
		}
		return strconv.Itoa(n), nil
	case len(f) == 2:
		if i, ok := techIndex[f[0]]; ok {
			switch f[1] {
			case "level":
				return strconv.Itoa(sp.TechLevel[i]), nil
			case "knowledge":
				return strconv.Itoa(sp.TechKnowledge[i]), nil
			case "xp":
				return strconv.Itoa(sp.TechEps[i]), nil
			}
		}
		n, err := strconv.Atoi(f[1])
		if err != nil {
			break
		}
		switch f[0] {
		case "contact":
			return yesNo(model.ContactBit(sp.Contact, n-1)), nil
		case "ally":
			return yesNo(model.ContactBit(sp.Ally, n-1)), nil
		case "enemy":
			return yesNo(model.ContactBit(sp.Enemy, n-1)), nil
		}
	}
	return "", fmt.Errorf("bad species field %q", field)
}

// colonyField reads a field of the species' live colony with the given
// name: exists, pop, mi, ma (mining and manufacturing base), shipyards,
// status (its status bits by name), hiding, hidden, siege (the siege
// effect), iu install and au install (units waiting to be installed), at
// ("x y z pn"), or an item abbreviation.
func colonyField(sp *model.Species, name, field string) (string, error) {
	var np *model.Nampla
	for _, c := range sp.Namplas {
		if c.PN != 99 && c.Name == name {
			np = c
		}
	}
	if field == "exists" {
		return yesNo(np != nil), nil
	}
	if np == nil {
		return "", fmt.Errorf("SP %s has no colony %s", sp.Name, name)
	}
	if i := slices.Index(model.ItemAbbr[:], field); i >= 0 {
		return strconv.Itoa(np.ItemQuantity[i]), nil
	}
	switch field {
	case "pop":
		return strconv.Itoa(np.PopUnits), nil
	case "mi":
		return strconv.Itoa(np.MiBase), nil
	case "ma":
		return strconv.Itoa(np.MaBase), nil
	case "shipyards":
		return strconv.Itoa(np.Shipyards), nil
	case "status":
		return colonyStatus(np.Status), nil
	case "hiding":
		return strconv.Itoa(np.Hiding), nil
	case "hidden":
		return strconv.Itoa(np.Hidden), nil
	case "siege":
		return strconv.Itoa(np.SiegeEff), nil
	case "iu install":
		return strconv.Itoa(np.IUsToInstall), nil
	case "au install":
		return strconv.Itoa(np.AUsToInstall), nil
	case "iu needed":
		return strconv.Itoa(np.IUsNeeded), nil
	case "au needed":
		return strconv.Itoa(np.AUsNeeded), nil
	case "auto iu":
		return strconv.Itoa(np.AutoIUs), nil
	case "ambush":
		return strconv.Itoa(np.UseOnAmbush), nil
	case "at":
		return fmt.Sprintf("%d %d %d %d", np.X, np.Y, np.Z, np.PN), nil
	}
	return "", fmt.Errorf("bad colony field %q", field)
}

// colonyStatus names a colony's status bits.
func colonyStatus(st int) string {
	var names []string
	for _, b := range []struct {
		bit  int
		name string
	}{
		{model.HomePlanet, "home"}, {model.Colony, "colony"}, {model.Populated, "populated"},
		{model.MiningColony, "mining"}, {model.ResortColony, "resort"}, {model.DisbandedColony, "disbanded"},
	} {
		if st&b.bit != 0 {
			names = append(names, b.name)
		}
	}
	return strings.Join(names, " ")
}

// shipStatus names the ship status codes.
var shipStatus = map[int]string{
	model.UnderConstruction: "under construction", model.OnSurface: "on surface", model.InOrbit: "in orbit",
	model.InDeepSpace: "in deep space", model.JumpedInCombat: "jumped in combat", model.ForcedJump: "forced jump",
}

// shipField reads a field of the species' live ship with the given name:
// exists, at ("x y z pn, status"), class (its class and tonnage, as "TR3"
// or "ES"), age, cost (remaining cost), jumped (just jumped), dest
// ("x y z"), or an item abbreviation.
func shipField(sp *model.Species, name, field string) (string, error) {
	sh := liveShip(sp, name)
	if field == "exists" {
		return yesNo(sh != nil), nil
	}
	if sh == nil {
		return "", fmt.Errorf("SP %s has no ship %s", sp.Name, name)
	}
	if i := slices.Index(model.ItemAbbr[:], field); i >= 0 {
		return strconv.Itoa(sh.ItemQuantity[i]), nil
	}
	switch field {
	case "at":
		return fmt.Sprintf("%d %d %d %d, %s", sh.X, sh.Y, sh.Z, sh.PN, shipStatus[sh.Status]), nil
	case "class":
		c := model.ShipAbbr[sh.Class]
		if sh.Class == model.TR || sh.Class == model.BA {
			c += strconv.Itoa(sh.Tonnage)
		}
		return c + model.ShipType[sh.ShipType], nil
	case "age":
		return strconv.Itoa(sh.Age), nil
	case "cost":
		return strconv.Itoa(sh.RemainingCost), nil
	case "jumped":
		return strconv.Itoa(sh.JustJumped), nil
	case "dest":
		return fmt.Sprintf("%d %d %d", sh.DestX, sh.DestY, sh.DestZ), nil
	}
	return "", fmt.Errorf("bad ship field %q", field)
}

// planetField reads a field of a planet.
func planetField(p *model.Planet, field string) (string, error) {
	switch field {
	case "temp":
		return strconv.Itoa(p.TemperatureClass), nil
	case "pressure":
		return strconv.Itoa(p.PressureClass), nil
	case "md":
		return strconv.Itoa(p.MiningDifficulty), nil
	case "efficiency":
		return strconv.Itoa(p.EconEfficiency), nil
	}
	if g := slices.Index(model.GasString[:], field); g > 0 {
		for i, code := range p.Gas {
			if code == g {
				return strconv.Itoa(p.GasPercent[i]), nil
			}
		}
		return "0", nil
	}
	return "", fmt.Errorf("bad planet field %q", field)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

// TestRulesCoverEveryCommandAndPhase checks that the rules table has a rule
// for every order command a phase accepts and for every phase.
func TestRulesCoverEveryCommandAndPhase(t *testing.T) {
	covered := map[string]bool{}
	for _, r := range rules {
		covered[r.covers] = true
	}
	for _, sec := range orders.Sections() {
		for _, v := range sec.Verbs() {
			if name := strings.ToUpper(v.String()); !covered[name] {
				t.Errorf("no rule covers the %s command (%s section)", name, sec)
			}
		}
	}
	for _, phase := range engine.PhaseNames() {
		if !covered[phase] {
			t.Errorf("no rule covers the %s phase", phase)
		}
	}
}
