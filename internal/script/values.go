package script

import (
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
)

// techNames are the attribute names of the tech levels, in model order.
var techNames = [6]string{"mi", "ma", "ml", "gv", "ls", "bi"}

func newStruct(d starlark.StringDict) *starlarkstruct.Struct {
	return starlarkstruct.FromStringDict(starlarkstruct.Default, d)
}

func optInt(n int, ok bool) starlark.Value {
	if !ok {
		return starlark.None
	}
	return starlark.MakeInt(n)
}

func ints(values []int) *starlark.List {
	out := make([]starlark.Value, len(values))
	for i, v := range values {
		out[i] = starlark.MakeInt(v)
	}
	return starlark.NewList(out)
}

func techValue(levels [6]int) *starlarkstruct.Struct {
	d := starlark.StringDict{}
	for i, name := range techNames {
		d[name] = starlark.MakeInt(levels[i])
	}
	return newStruct(d)
}

func gasName(code int) starlark.Value {
	if code <= 0 || code >= len(model.GasString) {
		return starlark.None
	}
	return starlark.String(model.GasString[code])
}

func gasList(codes []int) *starlark.List {
	var out []starlark.Value
	for _, c := range codes {
		if c != 0 {
			out = append(out, gasName(c))
		}
	}
	return starlark.NewList(out)
}

// items returns the non-zero quantities of an inventory keyed by item
// abbreviation, in item order.
func items(q [model.MaxItems]int) *starlark.Dict {
	d := starlark.NewDict(0)
	for i, n := range q {
		if n != 0 {
			_ = d.SetKey(starlark.String(model.ItemAbbr[i]), starlark.MakeInt(n))
		}
	}
	return d
}

func contactList(w *model.World, sp *model.Species, bits [model.NumContactWords]uint32, requireContact bool) *starlark.List {
	var out []starlark.Value
	for _, other := range w.Species {
		idx := other.ID - 1
		if !model.ContactBit(bits, idx) {
			continue
		}
		if requireContact && !model.ContactBit(sp.Contact, idx) {
			continue
		}
		out = append(out, newStruct(starlark.StringDict{
			"no":   starlark.MakeInt(other.ID),
			"name": starlark.String(other.Name),
		}))
	}
	return starlark.NewList(out)
}

func speciesValue(w *model.World, sp *model.Species) starlark.Value {
	home := starlark.Value(starlark.None)
	if len(sp.Namplas) > 0 {
		np := sp.Namplas[0]
		home = newStruct(starlark.StringDict{
			"name": starlark.String(np.Name),
			"x":    starlark.MakeInt(np.X), "y": starlark.MakeInt(np.Y), "z": starlark.MakeInt(np.Z), "pn": starlark.MakeInt(np.PN),
		})
	}
	return newStruct(starlark.StringDict{
		"no":        starlark.MakeInt(sp.ID),
		"name":      starlark.String(sp.Name),
		"govt_name": starlark.String(sp.GovtName),
		"govt_type": starlark.String(sp.GovtType),
		"home":      home,
		"tech":      techValue(sp.TechLevel),
		"knowledge": techValue(sp.TechKnowledge),
		"required_gas": newStruct(starlark.StringDict{
			"gas": gasName(sp.RequiredGas), "min": starlark.MakeInt(sp.RequiredGasMin), "max": starlark.MakeInt(sp.RequiredGasMax),
		}),
		"neutral_gases":      gasList(sp.NeutralGas[:]),
		"poison_gases":       gasList(sp.PoisonGas[:]),
		"econ_units":         starlark.MakeInt(sp.EconUnits),
		"hp_original_base":   starlark.MakeInt(sp.HpOriginalBase),
		"auto_orders":        starlark.Bool(sp.AutoOrders),
		"fleet_cost":         starlark.MakeInt(sp.FleetCost),
		"fleet_percent_cost": starlark.MakeInt(sp.FleetPercentCost),
		"colonies":           starlark.MakeInt(countNamed(sp)),
		"ships":              starlark.MakeInt(countShips(sp)),
		"contacts":           contactList(w, sp, sp.Contact, false),
		"allies":             contactList(w, sp, sp.Ally, true),
		"enemies":            contactList(w, sp, sp.Enemy, true),
	})
}

func countNamed(sp *model.Species) int {
	n := 0
	for _, np := range sp.Namplas[:sp.NumNamplas] {
		if np.PN != 99 {
			n++
		}
	}
	return n
}

func countShips(sp *model.Species) int {
	n := 0
	for _, sh := range sp.Ships[:sp.NumShips] {
		if sh.PN != 99 {
			n++
		}
	}
	return n
}

// colonyKind names a named planet as the turn report heads it.
func colonyKind(status int) string {
	switch {
	case status&model.HomePlanet != 0:
		return "home"
	case status&model.MiningColony != 0:
		return "mining"
	case status&model.ResortColony != 0:
		return "resort"
	case status&model.Populated != 0:
		return "colony"
	}
	return "planet"
}

func colonyValue(sp *model.Species, np *model.Nampla) starlark.Value {
	economy := starlark.Value(starlark.None)
	if np.Status&model.Populated != 0 && np.Planet != nil {
		e := engine.PlanetEconomy(sp, np)
		economy = newStruct(starlark.StringDict{
			"lsn":           starlark.MakeInt(e.LSN),
			"penalty":       starlark.MakeInt(e.Penalty),
			"raw_materials": starlark.MakeInt(e.RawMaterials),
			"capacity":      starlark.MakeInt(e.Capacity),
			"carried_rm":    starlark.MakeInt(e.CarriedRM),
			"available":     starlark.MakeInt(e.Available),
			"surplus":       starlark.MakeInt(e.Surplus),
			"maintenance":   starlark.MakeInt(e.Maintenance),
			"spendable":     starlark.MakeInt(e.Spendable),
			"colony_eus":    starlark.MakeInt(e.ColonyEUs),
		})
	}
	return newStruct(starlark.StringDict{
		"species":        starlark.MakeInt(sp.ID),
		"name":           starlark.String(np.Name),
		"x":              starlark.MakeInt(np.X),
		"y":              starlark.MakeInt(np.Y),
		"z":              starlark.MakeInt(np.Z),
		"pn":             starlark.MakeInt(np.PN),
		"kind":           starlark.String(colonyKind(np.Status)),
		"populated":      starlark.Bool(np.Status&model.Populated != 0),
		"disbanded":      starlark.Bool(np.Status&model.DisbandedColony != 0),
		"shipyards":      starlark.MakeInt(np.Shipyards),
		"mi_base":        starlark.MakeInt(np.MiBase),
		"ma_base":        starlark.MakeInt(np.MaBase),
		"pop_units":      starlark.MakeInt(np.PopUnits),
		"ius_needed":     starlark.MakeInt(np.IUsNeeded),
		"aus_needed":     starlark.MakeInt(np.AUsNeeded),
		"auto_ius":       starlark.MakeInt(np.AutoIUs),
		"auto_aus":       starlark.MakeInt(np.AutoAUs),
		"ius_to_install": starlark.MakeInt(np.IUsToInstall),
		"aus_to_install": starlark.MakeInt(np.AUsToInstall),
		"siege_eff":      starlark.MakeInt(np.SiegeEff),
		"ambush":         starlark.MakeInt(np.UseOnAmbush),
		"hidden":         starlark.Bool(np.Hidden != 0),
		"items":          items(np.ItemQuantity),
		"economy":        economy,
	})
}

var shipStatus = map[int]string{
	model.UnderConstruction: "under construction",
	model.OnSurface:         "on surface",
	model.InOrbit:           "in orbit",
	model.InDeepSpace:       "deep space",
	model.JumpedInCombat:    "jumped in combat",
	model.ForcedJump:        "forced jump",
}

// point names the colony a transport's loading or unloading point refers
// to: an index into the species' named planets, 9999 for the home planet.
func point(sp *model.Species, p int) starlark.Value {
	if p == 9999 {
		p = 0
	} else if p == 0 {
		return starlark.None
	}
	if p < 0 || p >= len(sp.Namplas) {
		return starlark.None
	}
	return starlark.String(sp.Namplas[p].Name)
}

func (h *Host) shipValue(sp *model.Species, sh *model.Ship) starlark.Value {
	dest := starlark.Value(starlark.None)
	if sh.DestX > 0 || sh.DestY > 0 || sh.DestZ > 0 {
		dest = newStruct(starlark.StringDict{
			"x": starlark.MakeInt(sh.DestX), "y": starlark.MakeInt(sh.DestY), "z": starlark.MakeInt(sh.DestZ),
		})
	}
	status, ok := shipStatus[sh.Status]
	if !ok {
		status = "unknown"
	}
	class := ""
	if sh.Class >= 0 && sh.Class < len(model.ShipAbbr) {
		class = model.ShipAbbr[sh.Class]
	}
	x := starlark.Value(starlark.MakeInt(sh.X))
	y := starlark.Value(starlark.MakeInt(sh.Y))
	z := starlark.Value(starlark.MakeInt(sh.Z))
	pn := starlark.Value(starlark.MakeInt(sh.PN))
	if h.species != 0 && (sh.Status == model.JumpedInCombat || sh.Status == model.ForcedJump) {
		x, y, z, pn = starlark.None, starlark.None, starlark.None, starlark.None
	}
	return newStruct(starlark.StringDict{
		"species":         starlark.MakeInt(sp.ID),
		"name":            starlark.String(sh.Name),
		"designation":     starlark.String(engine.ShipDesignation(sh)),
		"ship_class":      starlark.String(class),
		"tonnage":         starlark.MakeInt(sh.Tonnage),
		"sublight":        starlark.Bool(sh.ShipType == model.SubLight),
		"starbase":        starlark.Bool(sh.ShipType == model.Starbase),
		"x":               x,
		"y":               y,
		"z":               z,
		"pn":              pn,
		"status":          starlark.String(status),
		"age":             starlark.MakeInt(sh.Age),
		"remaining_cost":  starlark.MakeInt(sh.RemainingCost),
		"cargo":           items(sh.ItemQuantity),
		"cargo_room":      starlark.MakeInt(engine.CargoRoom(sh)),
		"loading_point":   point(sp, sh.LoadingPoint),
		"unloading_point": point(sp, sh.UnloadingPoint),
		"dest":            dest,
		"just_jumped":     starlark.Bool(sh.JustJumped != 0),
	})
}

// visitors lists the species numbers that have visited s.
func visitors(w *model.World, s *model.System) []int {
	var out []int
	for _, sp := range w.Species {
		if model.ContactBit(s.VisitedBy, sp.ID-1) {
			out = append(out, sp.ID)
		}
	}
	return out
}

func (h *Host) systemValue(w *model.World, s *model.System) starlark.Value {
	planets := starlark.Value(starlark.None)
	if h.species == 0 || model.ContactBit(s.ScannedBy, h.species-1) {
		planets = starlark.MakeInt(len(s.Planets))
	}
	d := starlark.StringDict{
		"x":       starlark.MakeInt(s.X),
		"y":       starlark.MakeInt(s.Y),
		"z":       starlark.MakeInt(s.Z),
		"star":    starlark.String(engine.StellarType(s)),
		"planets": planets,
	}
	if h.species == 0 {
		d["home_system"] = starlark.Bool(s.HomeSystem)
		d["visited_by"] = ints(visitors(w, s))
		d["visited"] = starlark.None
	} else {
		d["home_system"] = starlark.None
		d["visited_by"] = starlark.None
		d["visited"] = starlark.Bool(model.ContactBit(s.VisitedBy, h.species-1))
	}
	d["wormhole"] = starlark.None
	if s.WormHere {
		switch {
		case h.species == 0 || model.ContactBit(s.WormholeUsedBy, h.species-1):
			d["wormhole"] = newStruct(starlark.StringDict{
				"x": starlark.MakeInt(s.WormX), "y": starlark.MakeInt(s.WormY), "z": starlark.MakeInt(s.WormZ),
			})
		case model.ContactBit(s.ScannedBy, h.species-1):
			d["wormhole"] = newStruct(starlark.StringDict{
				"x": starlark.None, "y": starlark.None, "z": starlark.None,
			})
		}
	}
	return newStruct(d)
}

// scanValue is a system's planets as a scan shows them, with the life
// support sp needs on each when sp is not nil, and the named planets on
// them the scope may see.
func (h *Host) scanValue(w *model.World, s *model.System, sp *model.Species, scannedTurn starlark.Value) starlark.Value {
	var home *model.Planet
	if sp != nil {
		home = sp.HomePlanet()
	}
	planets := make([]starlark.Value, len(s.Planets))
	for i, p := range s.Planets {
		pn := i + 1
		var gases []starlark.Value
		for j, g := range p.Gas {
			if g != 0 && p.GasPercent[j] != 0 {
				gases = append(gases, newStruct(starlark.StringDict{
					"gas": gasName(g), "percent": starlark.MakeInt(p.GasPercent[j]),
				}))
			}
		}
		lsn := starlark.Value(starlark.None)
		if sp != nil {
			lsn = starlark.MakeInt(engine.LifeSupportNeeded(sp, home, p))
		}
		var named []starlark.Value
		hasPopulated := false
		for _, other := range w.Species {
			if h.species != 0 && other.ID != h.species {
				continue
			}
			for _, np := range other.Namplas[:other.NumNamplas] {
				if np.PN == pn && np.X == s.X && np.Y == s.Y && np.Z == s.Z {
					if h.species != 0 && np.Status&model.Populated != 0 {
						hasPopulated = true
					}
					named = append(named, newStruct(starlark.StringDict{
						"species": starlark.MakeInt(other.ID),
						"name":    starlark.String(np.Name),
						"kind":    starlark.String(colonyKind(np.Status)),
					}))
				}
			}
		}
		econEff := starlark.Value(starlark.None)
		if h.species == 0 || hasPopulated {
			econEff = starlark.MakeInt(p.EconEfficiency)
		}
		planets[i] = newStruct(starlark.StringDict{
			"pn":                starlark.MakeInt(pn),
			"diameter":          starlark.MakeInt(p.Diameter),
			"gravity":           starlark.MakeInt(p.Gravity),
			"temperature_class": starlark.MakeInt(p.TemperatureClass),
			"pressure_class":    starlark.MakeInt(p.PressureClass),
			"mining_difficulty": starlark.MakeInt(p.MiningDifficulty),
			"econ_efficiency":   econEff,
			"gases":             starlark.NewList(gases),
			"lsn":               lsn,
			"named":             starlark.NewList(named),
		})
	}
	return newStruct(starlark.StringDict{
		"x":            starlark.MakeInt(s.X),
		"y":            starlark.MakeInt(s.Y),
		"z":            starlark.MakeInt(s.Z),
		"star":         starlark.String(engine.StellarType(s)),
		"scanned_turn": scannedTurn,
		"planets":      starlark.NewList(planets),
	})
}
