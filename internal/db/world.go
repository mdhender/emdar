package db

// The world of a game at a turn: reading a model.World as of a turn from the
// world_* tables and writing a turn's changes to them, as
// docs/temporal-data.md describes. A world is first turned into rows, one
// list per table, and it is rows that are read, compared and written, so
// every table is handled by the same code and only the mapping between a
// World and its rows is written per table (worldRows and buildWorld).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mdhender/emdar/internal/cerrs"
	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// worldTable describes a world table whose rows are compared and written
// alike: the fixed tables and those read as of a turn.
type worldTable struct {
	name string
	// key names the columns of the primary key between game_id and turn_no.
	// They are all integers.
	key []string
	// cols names the other columns, each an integer or text.
	cols []string
	// fixed marks a table made in turn 0 and never changed: it has no turn_no.
	fixed bool
	// sparse marks a table where a key with no row in effect holds zeros.
	sparse bool
}

// worldRow is one row of a worldTable: its key and its other values, which
// are int64 or string.
type worldRow struct {
	key  []int64
	vals []any
}

var (
	planetCols = []string{"temperature_class", "pressure_class", "special", "diameter", "gravity",
		"mining_difficulty", "md_increase", "econ_efficiency", "message"}

	tblSystem = &worldTable{name: "world_system", fixed: true, key: []string{"x", "y", "z"},
		cols: []string{"star_type", "color", "size", "home_system", "worm_here", "worm_x", "worm_y", "worm_z", "message"}}
	tblTemplatePlanet = &worldTable{name: "world_template_planet", fixed: true, key: []string{"num_planets", "orbit"}, cols: planetCols}
	tblTemplateGas    = &worldTable{name: "world_template_planet_gas", fixed: true, sparse: true,
		key: []string{"num_planets", "orbit", "slot"}, cols: []string{"gas", "percent"}}

	tblGalaxy    = &worldTable{name: "world_galaxy", cols: []string{"turn_number", "num_species", "d_num_species", "radius"}}
	tblPlanet    = &worldTable{name: "world_planet", key: []string{"x", "y", "z", "orbit"}, cols: planetCols}
	tblPlanetGas = &worldTable{name: "world_planet_gas", sparse: true,
		key: []string{"x", "y", "z", "orbit", "slot"}, cols: []string{"gas", "percent"}}
	tblSpecies = &worldTable{name: "world_species", key: []string{"species_id"},
		cols: []string{"name", "govt_name", "govt_type", "x", "y", "z", "pn", "required_gas", "required_gas_min",
			"required_gas_max", "auto_orders", "hp_original_base", "econ_units", "fleet_cost", "fleet_percent_cost",
			"num_namplas", "num_ships"}}
	tblNeutralGas = &worldTable{name: "world_species_neutral_gas", sparse: true, key: []string{"species_id", "slot"}, cols: []string{"gas"}}
	tblPoisonGas  = &worldTable{name: "world_species_poison_gas", sparse: true, key: []string{"species_id", "slot"}, cols: []string{"gas"}}
	tblTech       = &worldTable{name: "world_species_tech", sparse: true, key: []string{"species_id", "tech"},
		cols: []string{"level", "init_level", "knowledge", "eps"}}
	tblVisit    = &worldTable{name: "world_system_visit", sparse: true, key: []string{"species_id", "x", "y", "z"}, cols: []string{"is_active"}}
	tblScan     = &worldTable{name: "world_system_scan", sparse: true, key: []string{"species_id", "x", "y", "z"}, cols: []string{"is_active", "scanned_turn"}}
	tblWormhole = &worldTable{name: "world_system_wormhole", sparse: true, key: []string{"species_id", "x", "y", "z"}, cols: []string{"is_active"}}
	tblContact  = &worldTable{name: "world_species_contact", sparse: true, key: []string{"species_id", "contact_id"}, cols: []string{"is_active"}}
	tblAlly     = &worldTable{name: "world_species_ally", sparse: true, key: []string{"species_id", "ally_id"}, cols: []string{"is_active"}}
	tblEnemy    = &worldTable{name: "world_species_enemy", sparse: true, key: []string{"species_id", "enemy_id"}, cols: []string{"is_active"}}
	tblNampla   = &worldTable{name: "world_nampla", key: []string{"species_id", "idx"},
		cols: []string{"name", "x", "y", "z", "pn", "status", "hiding", "hidden", "siege_eff", "shipyards",
			"ius_needed", "aus_needed", "auto_ius", "auto_aus", "ius_to_install", "aus_to_install",
			"mi_base", "ma_base", "pop_units", "use_on_ambush", "message", "special"}}
	tblNamplaItem = &worldTable{name: "world_nampla_item", sparse: true, key: []string{"species_id", "idx", "item"}, cols: []string{"quantity"}}
	tblShip       = &worldTable{name: "world_ship", key: []string{"species_id", "idx"},
		cols: []string{"name", "x", "y", "z", "pn", "status", "ship_type", "dest_x", "dest_y", "dest_z",
			"just_jumped", "arrived_via_wormhole", "class", "tonnage", "age", "remaining_cost",
			"loading_point", "unloading_point", "special"}}
	tblShipItem = &worldTable{name: "world_ship_item", sparse: true, key: []string{"species_id", "idx", "item"}, cols: []string{"quantity"}}
)

// worldFixedTables are the world tables with no turn: setup makes them during
// turn 0 and no later turn writes them.
var worldFixedTables = []*worldTable{tblSystem, tblTemplatePlanet, tblTemplateGas}

// worldDatedTables are the world tables read as of a turn.
var worldDatedTables = []*worldTable{
	tblGalaxy, tblPlanet, tblPlanetGas, tblSpecies, tblNeutralGas, tblPoisonGas, tblTech,
	tblVisit, tblScan, tblWormhole, tblContact, tblAlly, tblEnemy, tblNampla, tblNamplaItem, tblShip, tblShipItem,
}

// worldTurnTables names every world table whose rows belong to a turn.
var worldTurnTables = func() []string {
	names := []string{
		"world_message", "world_species_log", "world_transaction", "world_location", "world_report",
		"knowledge_planet_scan_gas", "knowledge_planet_scan", "knowledge_system_scan", "knowledge_wormhole_dest",
	}
	for _, t := range worldDatedTables {
		names = append(names, t.name)
	}
	return names
}()

// asOfQuery returns the query for the rows of a dated table in effect at a
// turn (?2) of a game (?1), in key order.
func (t *worldTable) asOfQuery() string {
	same := []string{"game_id = a.game_id"}
	for _, k := range t.key {
		same = append(same, fmt.Sprintf("%s = a.%[1]s", k))
	}
	return fmt.Sprintf(`SELECT %s FROM %s a WHERE a.game_id = ?1 AND a.turn_no =
		(SELECT MAX(turn_no) FROM %[2]s WHERE %s AND turn_no <= ?2)%s`,
		t.columnList("a."), t.name, strings.Join(same, " AND "), t.orderBy("a."))
}

// columnList returns the table's key and value columns, each with a prefix.
func (t *worldTable) columnList(prefix string) string {
	var cols []string
	for _, c := range slices.Concat(t.key, t.cols) {
		cols = append(cols, prefix+c)
	}
	return strings.Join(cols, ", ")
}

// orderBy returns the clause that puts rows in key order.
func (t *worldTable) orderBy(prefix string) string {
	if len(t.key) == 0 {
		return ""
	}
	var cols []string
	for _, k := range t.key {
		cols = append(cols, prefix+k)
	}
	return " ORDER BY " + strings.Join(cols, ", ")
}

// read returns the table's rows for a game in key order.
func (t *worldTable) read(conn *sqlite.Conn, game int64, turn int) ([]worldRow, error) {
	query, args := t.asOfQuery(), []any{game, turn}
	if t.fixed {
		query = fmt.Sprintf("SELECT %s FROM %s WHERE game_id = ?%s", t.columnList(""), t.name, t.orderBy(""))
		args = []any{game}
	}
	var out []worldRow
	err := sqlitex.Execute(conn, query, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			r := worldRow{key: make([]int64, len(t.key)), vals: make([]any, len(t.cols))}
			for i := range r.key {
				r.key[i] = stmt.ColumnInt64(i)
			}
			for i := range r.vals {
				if c := len(t.key) + i; stmt.ColumnType(c) == sqlite.TypeText {
					r.vals[i] = stmt.ColumnText(c)
				} else {
					r.vals[i] = stmt.ColumnInt64(c)
				}
			}
			if !t.sparse || !r.zero() {
				out = append(out, r)
			}
			return nil
		},
	})
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.name, err)
	}
	return out, nil
}

// insert adds one row of the table, dated turn unless the table is fixed.
func (t *worldTable) insert(conn *sqlite.Conn, game int64, turn int, r worldRow) error {
	names, args := []string{"game_id"}, []any{game}
	if !t.fixed {
		names, args = append(names, "turn_no"), append(args, turn)
	}
	names = append(names, t.key...)
	for _, k := range r.key {
		args = append(args, k)
	}
	names, args = append(names, t.cols...), append(args, r.vals...)
	query := fmt.Sprintf("INSERT INTO %s (%s) VALUES (?%s)", t.name, strings.Join(names, ", "), strings.Repeat(", ?", len(names)-1))
	if err := sqlitex.Execute(conn, query, &sqlitex.ExecOptions{Args: args}); err != nil {
		return fmt.Errorf("write %s %v: %w", t.name, r.key, err)
	}
	return nil
}

// zero reports whether every value of the row is zero.
func (r worldRow) zero() bool {
	for _, v := range r.vals {
		if v != any(int64(0)) && v != any("") {
			return false
		}
	}
	return true
}

// keyOf returns a row's key as a map key.
func keyOf(key []int64) string { return fmt.Sprint(key) }

// changes returns the rows to write for a turn so that the table, read as of
// that turn, holds next where it held base as of the turn before.
func (t *worldTable) changes(base, next []worldRow) ([]worldRow, error) {
	old := make(map[string]worldRow, len(base))
	for _, r := range base {
		old[keyOf(r.key)] = r
	}
	var out []worldRow
	for _, r := range next {
		k := keyOf(r.key)
		if was, ok := old[k]; !ok || !slices.Equal(was.vals, r.vals) {
			out = append(out, r)
		}
		delete(old, k)
	}
	for _, r := range base {
		if _, gone := old[keyOf(r.key)]; !gone {
			continue
		}
		if !t.sparse {
			return nil, fmt.Errorf("%s %v was in the game at the turn before and is not now", t.name, r.key)
		}
		zeros := make([]any, len(r.vals))
		for i := range zeros {
			zeros[i] = int64(0)
		}
		out = append(out, worldRow{key: r.key, vals: zeros})
	}
	return out, nil
}

// speciesIDs maps between the engine's species numbers and the species rows of a game.
type speciesIDs struct {
	id map[int]int64 // by species number
	no map[int64]int // by species row
}

// readSpeciesIDs returns the species of a game that have a species number.
func readSpeciesIDs(conn *sqlite.Conn, game int64) (speciesIDs, error) {
	ids := speciesIDs{id: map[int]int64{}, no: map[int64]int{}}
	err := sqlitex.Execute(conn, `SELECT id, species_no FROM species WHERE game_id = ? AND species_no IS NOT NULL`, &sqlitex.ExecOptions{
		Args: []any{game},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			ids.id[stmt.ColumnInt(1)] = stmt.ColumnInt64(0)
			ids.no[stmt.ColumnInt64(0)] = stmt.ColumnInt(1)
			return nil
		},
	})
	return ids, err
}

func ints(v ...int) []any {
	out := make([]any, len(v))
	for i, n := range v {
		out[i] = int64(n)
	}
	return out
}

func flag(b bool) int {
	if b {
		return 1
	}
	return 0
}

func planetVals(p *model.Planet) []any {
	return ints(p.TemperatureClass, p.PressureClass, p.Special, p.Diameter, p.Gravity,
		p.MiningDifficulty, p.MdIncrease, p.EconEfficiency, p.Message)
}

func setPlanet(p *model.Planet, v []any) {
	for i, dst := range []*int{&p.TemperatureClass, &p.PressureClass, &p.Special, &p.Diameter, &p.Gravity,
		&p.MiningDifficulty, &p.MdIncrease, &p.EconEfficiency, &p.Message} {
		*dst = int(v[i].(int64))
	}
}

func relations(key []int64, bits [model.NumContactWords]uint32, ids speciesIDs, w *model.World) []worldRow {
	var out []worldRow
	for _, other := range w.Species {
		if model.ContactBit(bits, other.ID-1) {
			out = append(out, worldRow{key: append(slices.Clone(key), ids.id[other.ID]), vals: ints(1)})
		}
	}
	return out
}

func sortRows(rows []worldRow) {
	slices.SortFunc(rows, func(a, b worldRow) int { return slices.Compare(a.key, b.key) })
}

// worldRows returns w as the rows of each fixed and dated table, by table name, in key order.
func worldRows(w *model.World, ids speciesIDs) (map[string][]worldRow, error) {
	rows := map[string][]worldRow{}
	add := func(t *worldTable, key []int64, vals []any) {
		r := worldRow{key: key, vals: vals}
		if t.sparse && r.zero() {
			return
		}
		rows[t.name] = append(rows[t.name], r)
	}
	k := func(v ...int) []int64 {
		out := make([]int64, len(v))
		for i, n := range v {
			out[i] = int64(n)
		}
		return out
	}

	add(tblGalaxy, nil, ints(w.Galaxy.TurnNumber, w.Galaxy.NumSpecies, w.Galaxy.DNumSpecies, w.Galaxy.Radius))
	for _, s := range w.Systems {
		add(tblSystem, k(s.X, s.Y, s.Z), ints(s.Type, s.Color, s.Size, flag(s.HomeSystem), flag(s.WormHere), s.WormX, s.WormY, s.WormZ, s.Message))
		for _, p := range s.Planets {
			add(tblPlanet, k(s.X, s.Y, s.Z, p.Orbit), planetVals(p))
			for slot, gas := range p.Gas {
				add(tblPlanetGas, k(s.X, s.Y, s.Z, p.Orbit, slot), ints(gas, p.GasPercent[slot]))
			}
		}
	}
	for n, planets := range w.HomeSystemTemplates {
		for _, p := range planets {
			add(tblTemplatePlanet, k(n, p.Orbit), planetVals(p))
			for slot, gas := range p.Gas {
				add(tblTemplateGas, k(n, p.Orbit, slot), ints(gas, p.GasPercent[slot]))
			}
		}
	}
	for _, sp := range w.Species {
		id, ok := ids.id[sp.ID]
		if !ok {
			return nil, fmt.Errorf("species %d (%s) has no species row with that number in this game", sp.ID, sp.Name)
		}
		sk := []int64{id}
		add(tblSpecies, sk, append([]any{sp.Name, sp.GovtName, sp.GovtType}, ints(sp.X, sp.Y, sp.Z, sp.PN,
			sp.RequiredGas, sp.RequiredGasMin, sp.RequiredGasMax, flag(sp.AutoOrders), sp.HpOriginalBase, sp.EconUnits,
			sp.FleetCost, sp.FleetPercentCost, sp.NumNamplas, sp.NumShips)...))
		for slot, gas := range sp.NeutralGas {
			add(tblNeutralGas, append(slices.Clone(sk), int64(slot)), ints(gas))
		}
		for slot, gas := range sp.PoisonGas {
			add(tblPoisonGas, append(slices.Clone(sk), int64(slot)), ints(gas))
		}
		for tech := range sp.TechLevel {
			add(tblTech, append(slices.Clone(sk), int64(tech)),
				ints(sp.TechLevel[tech], sp.InitTechLevel[tech], sp.TechKnowledge[tech], sp.TechEps[tech]))
		}
		rows[tblContact.name] = append(rows[tblContact.name], relations(sk, sp.Contact, ids, w)...)
		rows[tblAlly.name] = append(rows[tblAlly.name], relations(sk, sp.Ally, ids, w)...)
		rows[tblEnemy.name] = append(rows[tblEnemy.name], relations(sk, sp.Enemy, ids, w)...)
		for _, s := range w.Systems {
			if model.ContactBit(s.VisitedBy, sp.ID-1) {
				add(tblVisit, append(slices.Clone(sk), k(s.X, s.Y, s.Z)...), ints(1))
			}
			if turn, ok := s.LastScanned(sp.ID); ok {
				add(tblScan, append(slices.Clone(sk), k(s.X, s.Y, s.Z)...), ints(1, turn))
			}
			if model.ContactBit(s.WormholeUsedBy, sp.ID-1) {
				add(tblWormhole, append(slices.Clone(sk), k(s.X, s.Y, s.Z)...), ints(1))
			}
		}
		for idx, np := range sp.Namplas {
			nk := append(slices.Clone(sk), int64(idx))
			add(tblNampla, nk, append([]any{np.Name}, ints(np.X, np.Y, np.Z, np.PN, np.Status, np.Hiding, np.Hidden,
				np.SiegeEff, np.Shipyards, np.IUsNeeded, np.AUsNeeded, np.AutoIUs, np.AutoAUs, np.IUsToInstall,
				np.AUsToInstall, np.MiBase, np.MaBase, np.PopUnits, np.UseOnAmbush, np.Message, np.Special)...))
			for item, n := range np.ItemQuantity {
				add(tblNamplaItem, append(slices.Clone(nk), int64(item)), ints(n))
			}
		}
		for idx, sh := range sp.Ships {
			hk := append(slices.Clone(sk), int64(idx))
			add(tblShip, hk, append([]any{sh.Name}, ints(sh.X, sh.Y, sh.Z, sh.PN, sh.Status, sh.ShipType,
				sh.DestX, sh.DestY, sh.DestZ, sh.JustJumped, sh.ArrivedViaWormhole, sh.Class, sh.Tonnage, sh.Age,
				sh.RemainingCost, sh.LoadingPoint, sh.UnloadingPoint, sh.Special)...))
			for item, n := range sh.ItemQuantity {
				add(tblShipItem, append(slices.Clone(hk), int64(item)), ints(n))
			}
		}
	}
	for _, r := range rows {
		sortRows(r)
	}
	return rows, nil
}

// buildWorld returns the World whose rows, by table name and in key order, are rows.
func buildWorld(rows map[string][]worldRow, ids speciesIDs) (*model.World, error) {
	w := &model.World{}
	n := func(v any) int { return int(v.(int64)) }
	for _, r := range rows[tblGalaxy.name] {
		w.Galaxy = model.Galaxy{TurnNumber: n(r.vals[0]), NumSpecies: n(r.vals[1]), DNumSpecies: n(r.vals[2]), Radius: n(r.vals[3])}
	}

	systems := map[[3]int64]*model.System{}
	for _, r := range rows[tblSystem.name] {
		v := r.vals
		s := &model.System{X: int(r.key[0]), Y: int(r.key[1]), Z: int(r.key[2]), Type: n(v[0]), Color: n(v[1]), Size: n(v[2]),
			HomeSystem: n(v[3]) != 0, WormHere: n(v[4]) != 0, WormX: n(v[5]), WormY: n(v[6]), WormZ: n(v[7]), Message: n(v[8])}
		w.Systems = append(w.Systems, s)
		systems[[3]int64(r.key)] = s
	}
	planets := map[[4]int64]*model.Planet{}
	for _, r := range rows[tblPlanet.name] {
		s := systems[[3]int64(r.key[:3])]
		if s == nil {
			return nil, fmt.Errorf("planet %v is in no star system", r.key)
		}
		p := &model.Planet{System: s, Orbit: int(r.key[3])}
		setPlanet(p, r.vals)
		s.Planets = append(s.Planets, p)
		planets[[4]int64(r.key)] = p
	}
	for _, r := range rows[tblPlanetGas.name] {
		p := planets[[4]int64(r.key[:4])]
		if p == nil || r.key[4] < 0 || int(r.key[4]) >= len(p.Gas) {
			return nil, fmt.Errorf("gas %v is on no planet", r.key)
		}
		p.Gas[r.key[4]], p.GasPercent[r.key[4]] = n(r.vals[0]), n(r.vals[1])
	}

	templates := map[[2]int64]*model.Planet{}
	for _, r := range rows[tblTemplatePlanet.name] {
		p := &model.Planet{Orbit: int(r.key[1])}
		setPlanet(p, r.vals)
		if w.HomeSystemTemplates == nil {
			w.HomeSystemTemplates = map[int][]*model.Planet{}
		}
		w.HomeSystemTemplates[int(r.key[0])] = append(w.HomeSystemTemplates[int(r.key[0])], p)
		templates[[2]int64(r.key)] = p
	}
	for _, r := range rows[tblTemplateGas.name] {
		p := templates[[2]int64(r.key[:2])]
		if p == nil || r.key[2] < 0 || int(r.key[2]) >= len(p.Gas) {
			return nil, fmt.Errorf("gas %v is on no template planet", r.key)
		}
		p.Gas[r.key[2]], p.GasPercent[r.key[2]] = n(r.vals[0]), n(r.vals[1])
	}

	species := map[int64]*model.Species{}
	for _, r := range rows[tblSpecies.name] {
		no, ok := ids.no[r.key[0]]
		if !ok {
			return nil, fmt.Errorf("species row %d has no species number", r.key[0])
		}
		v := r.vals
		sp := &model.Species{ID: no, Name: v[0].(string), GovtName: v[1].(string), GovtType: v[2].(string),
			X: n(v[3]), Y: n(v[4]), Z: n(v[5]), PN: n(v[6]), RequiredGas: n(v[7]), RequiredGasMin: n(v[8]),
			RequiredGasMax: n(v[9]), AutoOrders: n(v[10]) != 0, HpOriginalBase: n(v[11]), EconUnits: n(v[12]),
			FleetCost: n(v[13]), FleetPercentCost: n(v[14]), NumNamplas: n(v[15]), NumShips: n(v[16])}
		w.Species = append(w.Species, sp)
		species[r.key[0]] = sp
	}
	slices.SortFunc(w.Species, func(a, b *model.Species) int { return a.ID - b.ID })

	owner := func(t *worldTable, r worldRow, idx int64, size int) (*model.Species, error) {
		sp := species[r.key[0]]
		if sp == nil || idx < 0 || int(idx) >= size {
			return nil, fmt.Errorf("%s %v belongs to nothing in the game", t.name, r.key)
		}
		return sp, nil
	}
	for _, r := range rows[tblNeutralGas.name] {
		sp, err := owner(tblNeutralGas, r, r.key[1], len(model.Species{}.NeutralGas))
		if err != nil {
			return nil, err
		}
		sp.NeutralGas[r.key[1]] = n(r.vals[0])
	}
	for _, r := range rows[tblPoisonGas.name] {
		sp, err := owner(tblPoisonGas, r, r.key[1], len(model.Species{}.PoisonGas))
		if err != nil {
			return nil, err
		}
		sp.PoisonGas[r.key[1]] = n(r.vals[0])
	}
	for _, r := range rows[tblTech.name] {
		sp, err := owner(tblTech, r, r.key[1], len(model.Species{}.TechLevel))
		if err != nil {
			return nil, err
		}
		t := r.key[1]
		sp.TechLevel[t], sp.InitTechLevel[t], sp.TechKnowledge[t], sp.TechEps[t] = n(r.vals[0]), n(r.vals[1]), n(r.vals[2]), n(r.vals[3])
	}
	for _, rel := range []struct {
		t    *worldTable
		bits func(*model.Species) *[model.NumContactWords]uint32
	}{
		{tblContact, func(sp *model.Species) *[model.NumContactWords]uint32 { return &sp.Contact }},
		{tblAlly, func(sp *model.Species) *[model.NumContactWords]uint32 { return &sp.Ally }},
		{tblEnemy, func(sp *model.Species) *[model.NumContactWords]uint32 { return &sp.Enemy }},
	} {
		for _, r := range rows[rel.t.name] {
			sp, other := species[r.key[0]], species[r.key[1]]
			if sp == nil || other == nil {
				return nil, fmt.Errorf("%s %v names a species that is not in the game", rel.t.name, r.key)
			}
			model.SetSpeciesBit(rel.bits(sp), other.ID)
		}
	}
	for _, r := range rows[tblVisit.name] {
		sp, s := species[r.key[0]], systems[[3]int64(r.key[1:4])]
		if sp == nil || s == nil {
			return nil, fmt.Errorf("%s %v names a species or a star that is not in the game", tblVisit.name, r.key)
		}
		model.SetSpeciesBit(&s.VisitedBy, sp.ID)
	}
	for _, r := range rows[tblScan.name] {
		sp, s := species[r.key[0]], systems[[3]int64(r.key[1:4])]
		if sp == nil || s == nil {
			return nil, fmt.Errorf("%s %v names a species or a star that is not in the game", tblScan.name, r.key)
		}
		s.RecordScan(sp.ID, n(r.vals[1]))
	}
	for _, r := range rows[tblWormhole.name] {
		sp, s := species[r.key[0]], systems[[3]int64(r.key[1:4])]
		if sp == nil || s == nil {
			return nil, fmt.Errorf("%s %v names a species or a star that is not in the game", tblWormhole.name, r.key)
		}
		model.SetSpeciesBit(&s.WormholeUsedBy, sp.ID)
	}

	for _, r := range rows[tblNampla.name] {
		sp := species[r.key[0]]
		if sp == nil || int(r.key[1]) != len(sp.Namplas) {
			return nil, fmt.Errorf("%s %v is not the next colony of a species", tblNampla.name, r.key)
		}
		v := r.vals
		sp.Namplas = append(sp.Namplas, &model.Nampla{Name: v[0].(string), X: n(v[1]), Y: n(v[2]), Z: n(v[3]), PN: n(v[4]),
			Status: n(v[5]), Hiding: n(v[6]), Hidden: n(v[7]), SiegeEff: n(v[8]), Shipyards: n(v[9]),
			IUsNeeded: n(v[10]), AUsNeeded: n(v[11]), AutoIUs: n(v[12]), AutoAUs: n(v[13]), IUsToInstall: n(v[14]),
			AUsToInstall: n(v[15]), MiBase: n(v[16]), MaBase: n(v[17]), PopUnits: n(v[18]), UseOnAmbush: n(v[19]),
			Message: n(v[20]), Special: n(v[21])})
	}
	for _, r := range rows[tblNamplaItem.name] {
		sp := species[r.key[0]]
		if sp == nil || r.key[1] < 0 || int(r.key[1]) >= len(sp.Namplas) || r.key[2] < 0 || r.key[2] >= model.MaxItems {
			return nil, fmt.Errorf("%s %v is on no colony", tblNamplaItem.name, r.key)
		}
		sp.Namplas[r.key[1]].ItemQuantity[r.key[2]] = n(r.vals[0])
	}
	for _, r := range rows[tblShip.name] {
		sp := species[r.key[0]]
		if sp == nil || int(r.key[1]) != len(sp.Ships) {
			return nil, fmt.Errorf("%s %v is not the next ship of a species", tblShip.name, r.key)
		}
		v := r.vals
		sp.Ships = append(sp.Ships, &model.Ship{Name: v[0].(string), X: n(v[1]), Y: n(v[2]), Z: n(v[3]), PN: n(v[4]),
			Status: n(v[5]), ShipType: n(v[6]), DestX: n(v[7]), DestY: n(v[8]), DestZ: n(v[9]), JustJumped: n(v[10]),
			ArrivedViaWormhole: n(v[11]), Class: n(v[12]), Tonnage: n(v[13]), Age: n(v[14]), RemainingCost: n(v[15]),
			LoadingPoint: n(v[16]), UnloadingPoint: n(v[17]), Special: n(v[18])})
	}
	for _, r := range rows[tblShipItem.name] {
		sp := species[r.key[0]]
		if sp == nil || r.key[1] < 0 || int(r.key[1]) >= len(sp.Ships) || r.key[2] < 0 || r.key[2] >= model.MaxItems {
			return nil, fmt.Errorf("%s %v is on no ship", tblShipItem.name, r.key)
		}
		sp.Ships[r.key[1]].ItemQuantity[r.key[2]] = n(r.vals[0])
	}
	return w, nil
}

// turnReleased reports whether a turn of a game is released.
func turnReleased(conn *sqlite.Conn, game int64, turn int) (released bool, err error) {
	found := false
	err = sqlitex.Execute(conn, `SELECT released_at IS NOT NULL FROM turn WHERE game_id = ? AND turn_no = ?`, &sqlitex.ExecOptions{
		Args: []any{game, turn},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			found, released = true, stmt.ColumnBool(0)
			return nil
		},
	})
	if err == nil && !found {
		err = fmt.Errorf("game %d has no turn %d: %w", game, turn, cerrs.ErrNotExist)
	}
	return released, err
}

// loadWorld reads the World of a game as of a turn.
func loadWorld(conn *sqlite.Conn, game int64, turn int) (*model.World, error) {
	if _, err := turnReleased(conn, game, turn); err != nil {
		return nil, err
	}
	ids, err := readSpeciesIDs(conn, game)
	if err != nil {
		return nil, err
	}
	rows := map[string][]worldRow{}
	for _, t := range slices.Concat(worldFixedTables, worldDatedTables) {
		if rows[t.name], err = t.read(conn, game, turn); err != nil {
			return nil, err
		}
	}
	w, err := buildWorld(rows, ids)
	if err != nil {
		return nil, fmt.Errorf("game %d as of turn %d: %w", game, turn, err)
	}
	at := &sqlitex.ExecOptions{Args: []any{game, turn}}

	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		sp := w.SpeciesByNumber(ids.no[stmt.ColumnInt64(0)])
		if sp == nil {
			return fmt.Errorf("the log of species row %d belongs to no species of the game", stmt.ColumnInt64(0))
		}
		sp.Log = make([]byte, stmt.ColumnLen(1))
		stmt.ColumnBytes(1, sp.Log)
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT species_id, body FROM world_species_log WHERE game_id = ? AND turn_no = ?`, at); err != nil {
		return nil, err
	}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		w.Transactions = append(w.Transactions, model.Transaction{
			Type: stmt.ColumnInt(0), Donor: stmt.ColumnInt(1), Recipient: stmt.ColumnInt(2), Value: stmt.ColumnInt(3),
			X: stmt.ColumnInt(4), Y: stmt.ColumnInt(5), Z: stmt.ColumnInt(6), PN: stmt.ColumnInt(7),
			Number1: stmt.ColumnInt(8), Name1: stmt.ColumnText(9), Number2: stmt.ColumnInt(10), Name2: stmt.ColumnText(11),
			Number3: stmt.ColumnInt(12), Name3: stmt.ColumnText(13),
		})
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT type, donor, recipient, value, x, y, z, pn, number1, name1, number2, name2, number3, name3
		FROM world_transaction WHERE game_id = ? AND turn_no = ? ORDER BY seq`, at); err != nil {
		return nil, err
	}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		no, ok := ids.no[stmt.ColumnInt64(0)]
		if !ok {
			return fmt.Errorf("a location names species row %d, which has no species number", stmt.ColumnInt64(0))
		}
		w.Locations = append(w.Locations, model.Location{S: no, X: stmt.ColumnInt(1), Y: stmt.ColumnInt(2), Z: stmt.ColumnInt(3)})
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT species_id, x, y, z FROM world_location WHERE game_id = ? AND turn_no = ? ORDER BY seq`, at); err != nil {
		return nil, err
	}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		if w.Messages == nil {
			w.Messages = map[int]string{}
		}
		w.Messages[stmt.ColumnInt(0)] = stmt.ColumnText(1)
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT number, text FROM world_message WHERE game_id = ? AND turn_no <= ?`, at); err != nil {
		return nil, err
	}

	scanIdx := map[[5]int64]int{}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		spRowID := stmt.ColumnInt64(0)
		no, ok := ids.no[spRowID]
		if !ok {
			return fmt.Errorf("a system scan names species row %d, which has no species number", spRowID)
		}
		x, y, z := stmt.ColumnInt(1), stmt.ColumnInt(2), stmt.ColumnInt(3)
		seq := stmt.ColumnInt(4)
		idx := len(w.SystemScans)
		w.SystemScans = append(w.SystemScans, model.SystemScan{
			SpeciesID:  no,
			X:          x,
			Y:          y,
			Z:          z,
			Turn:       turn,
			Seq:        seq,
			NumPlanets: stmt.ColumnInt(5),
			WormHere:   stmt.ColumnInt(6) != 0,
		})
		scanIdx[[5]int64{spRowID, int64(x), int64(y), int64(z), int64(seq)}] = idx
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT species_id, x, y, z, seq, num_planets, worm_here
		FROM knowledge_system_scan WHERE game_id = ? AND turn_no = ? ORDER BY seq`, at); err != nil {
		return nil, err
	}
	planetIdx := map[[6]int64][2]int{}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		spRowID := stmt.ColumnInt64(0)
		x, y, z, seq := stmt.ColumnInt64(1), stmt.ColumnInt64(2), stmt.ColumnInt64(3), stmt.ColumnInt64(4)
		si, ok := scanIdx[[5]int64{spRowID, x, y, z, seq}]
		if !ok {
			return fmt.Errorf("a planet scan has no parent system scan (%d, %d, %d, %d, %d)", spRowID, x, y, z, seq)
		}
		orbit := stmt.ColumnInt(5)
		pi := len(w.SystemScans[si].Planets)
		w.SystemScans[si].Planets = append(w.SystemScans[si].Planets, model.PlanetScan{
			Orbit:            orbit,
			Diameter:         stmt.ColumnInt(6),
			Gravity:          stmt.ColumnInt(7),
			TemperatureClass: stmt.ColumnInt(8),
			PressureClass:    stmt.ColumnInt(9),
			MiningDifficulty: stmt.ColumnInt(10),
		})
		planetIdx[[6]int64{spRowID, x, y, z, seq, int64(orbit)}] = [2]int{si, pi}
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT species_id, x, y, z, seq, orbit, diameter, gravity, temperature_class, pressure_class, mining_difficulty
		FROM knowledge_planet_scan WHERE game_id = ? AND turn_no = ? ORDER BY seq, orbit`, at); err != nil {
		return nil, err
	}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		spRowID := stmt.ColumnInt64(0)
		x, y, z, seq, orbit := stmt.ColumnInt64(1), stmt.ColumnInt64(2), stmt.ColumnInt64(3), stmt.ColumnInt64(4), stmt.ColumnInt64(5)
		loc, ok := planetIdx[[6]int64{spRowID, x, y, z, seq, orbit}]
		if !ok {
			return fmt.Errorf("a planet scan gas has no parent planet scan (%d, %d, %d, %d, %d, %d)", spRowID, x, y, z, seq, orbit)
		}
		slot := stmt.ColumnInt(6)
		if slot < 0 || slot >= 4 {
			return fmt.Errorf("planet scan gas slot %d out of range", slot)
		}
		pl := &w.SystemScans[loc[0]].Planets[loc[1]]
		pl.Gas[slot] = stmt.ColumnInt(7)
		pl.GasPercent[slot] = stmt.ColumnInt(8)
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT species_id, x, y, z, seq, orbit, slot, gas, percent
		FROM knowledge_planet_scan_gas WHERE game_id = ? AND turn_no = ? ORDER BY seq, orbit, slot`, at); err != nil {
		return nil, err
	}
	at.ResultFunc = func(stmt *sqlite.Stmt) error {
		spRowID := stmt.ColumnInt64(0)
		no, ok := ids.no[spRowID]
		if !ok {
			return fmt.Errorf("a wormhole disclosure names species row %d, which has no species number", spRowID)
		}
		w.WormholeDests = append(w.WormholeDests, model.WormholeDest{
			SpeciesID: no,
			X:         stmt.ColumnInt(1),
			Y:         stmt.ColumnInt(2),
			Z:         stmt.ColumnInt(3),
			Turn:      turn,
			Seq:       stmt.ColumnInt(4),
			DestX:     stmt.ColumnInt(5),
			DestY:     stmt.ColumnInt(6),
			DestZ:     stmt.ColumnInt(7),
		})
		return nil
	}
	if err := sqlitex.Execute(conn, `SELECT species_id, x, y, z, seq, dest_x, dest_y, dest_z
		FROM knowledge_wormhole_dest WHERE game_id = ? AND turn_no = ? ORDER BY seq`, at); err != nil {
		return nil, err
	}

	w.Resolve()
	return w, nil
}

// deleteTurnRows deletes a turn's rows from every world table that has turns.
func deleteTurnRows(conn *sqlite.Conn, game int64, turn int) error {
	for _, table := range worldTurnTables {
		if err := sqlitex.Execute(conn, "DELETE FROM "+table+" WHERE game_id = ? AND turn_no = ?", &sqlitex.ExecOptions{Args: []any{game, turn}}); err != nil {
			return fmt.Errorf("delete turn %d of %s: %w", turn, table, err)
		}
	}
	return nil
}

// saveWorld makes w the state of a game as of its open turn, in a
// transaction of its own.
func saveWorld(conn *sqlite.Conn, game int64, turn int, w *model.World) (err error) {
	defer sqlitex.Transaction(conn)(&err)
	return writeWorld(conn, game, turn, w)
}

// writeWorld is saveWorld for a caller that holds the transaction.
func writeWorld(conn *sqlite.Conn, game int64, turn int, w *model.World) (err error) {
	released, err := turnReleased(conn, game, turn)
	if err != nil {
		return err
	}
	if released {
		return fmt.Errorf("turn %d of game %d is released: %w", turn, game, ErrTurnReleased)
	}
	ids, err := readSpeciesIDs(conn, game)
	if err != nil {
		return err
	}
	next, err := worldRows(w, ids)
	if err != nil {
		return err
	}
	if err := deleteTurnRows(conn, game, turn); err != nil {
		return err
	}

	if turn == 0 {
		for _, table := range []string{tblSystem.name, tblTemplatePlanet.name} {
			if err := sqlitex.Execute(conn, "DELETE FROM "+table+" WHERE game_id = ?", &sqlitex.ExecOptions{Args: []any{game}}); err != nil {
				return err
			}
		}
		for _, t := range worldFixedTables {
			for _, r := range next[t.name] {
				if err := t.insert(conn, game, turn, r); err != nil {
					return err
				}
			}
		}
	} else {
		for _, t := range worldFixedTables {
			stored, err := t.read(conn, game, turn)
			if err != nil {
				return err
			}
			if !slices.EqualFunc(stored, next[t.name], func(a, b worldRow) bool {
				return slices.Equal(a.key, b.key) && slices.Equal(a.vals, b.vals)
			}) {
				return fmt.Errorf("%s differs from what setup made: it is fixed after turn 0", t.name)
			}
		}
	}

	for _, t := range worldDatedTables {
		var base []worldRow
		if turn > 0 {
			if base, err = t.read(conn, game, turn-1); err != nil {
				return err
			}
		}
		changed, err := t.changes(base, next[t.name])
		if err != nil {
			return err
		}
		for _, r := range changed {
			if err := t.insert(conn, game, turn, r); err != nil {
				return err
			}
		}
	}

	sent := map[int]bool{}
	err = sqlitex.Execute(conn, `SELECT number FROM world_message WHERE game_id = ?`, &sqlitex.ExecOptions{
		Args:       []any{game},
		ResultFunc: func(stmt *sqlite.Stmt) error { sent[stmt.ColumnInt(0)] = true; return nil },
	})
	if err != nil {
		return err
	}
	numbers := make([]int, 0, len(w.Messages))
	for number := range w.Messages {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	for _, number := range numbers {
		if sent[number] {
			continue
		}
		if err := sqlitex.Execute(conn, `INSERT INTO world_message (game_id, number, turn_no, text) VALUES (?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, number, turn, w.Messages[number]}}); err != nil {
			return fmt.Errorf("write message %d: %w", number, err)
		}
	}

	for _, sp := range w.Species {
		if len(sp.Log) == 0 {
			continue
		}
		if err := sqlitex.Execute(conn, `INSERT INTO world_species_log (game_id, turn_no, species_id, body) VALUES (?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, turn, ids.id[sp.ID], sp.Log}}); err != nil {
			return fmt.Errorf("write the log of species %d: %w", sp.ID, err)
		}
	}
	for seq, tr := range w.Transactions {
		if err := sqlitex.Execute(conn, `INSERT INTO world_transaction
			(game_id, turn_no, seq, type, donor, recipient, value, x, y, z, pn, number1, name1, number2, name2, number3, name3)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, turn, seq, tr.Type, tr.Donor, tr.Recipient, tr.Value, tr.X, tr.Y, tr.Z, tr.PN,
				tr.Number1, tr.Name1, tr.Number2, tr.Name2, tr.Number3, tr.Name3}}); err != nil {
			return fmt.Errorf("write transaction %d: %w", seq, err)
		}
	}
	for seq, l := range w.Locations {
		id, ok := ids.id[l.S]
		if !ok {
			return fmt.Errorf("location %d names species %d, which has no species row", seq, l.S)
		}
		if err := sqlitex.Execute(conn, `INSERT INTO world_location (game_id, turn_no, seq, species_id, x, y, z) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, turn, seq, id, l.X, l.Y, l.Z}}); err != nil {
			return fmt.Errorf("write location %d: %w", seq, err)
		}
	}
	for seq, sc := range w.SystemScans {
		id, ok := ids.id[sc.SpeciesID]
		if !ok {
			return fmt.Errorf("system scan %d names species %d, which has no species row", seq, sc.SpeciesID)
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_system_scan
			(game_id, species_id, x, y, z, turn_no, seq, num_planets, worm_here)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, id, sc.X, sc.Y, sc.Z, turn, seq, sc.NumPlanets, flag(sc.WormHere)}}); err != nil {
			return fmt.Errorf("write system scan %d: %w", seq, err)
		}
		for _, pl := range sc.Planets {
			if err := sqlitex.Execute(conn, `INSERT INTO knowledge_planet_scan
				(game_id, species_id, x, y, z, turn_no, seq, orbit, diameter, gravity, temperature_class, pressure_class, mining_difficulty)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				&sqlitex.ExecOptions{Args: []any{game, id, sc.X, sc.Y, sc.Z, turn, seq, pl.Orbit,
					pl.Diameter, pl.Gravity, pl.TemperatureClass, pl.PressureClass, pl.MiningDifficulty}}); err != nil {
				return fmt.Errorf("write planet scan %d orbit %d: %w", seq, pl.Orbit, err)
			}
			for slot, gas := range pl.Gas {
				if gas == 0 && pl.GasPercent[slot] == 0 {
					continue
				}
				if err := sqlitex.Execute(conn, `INSERT INTO knowledge_planet_scan_gas
					(game_id, species_id, x, y, z, turn_no, seq, orbit, slot, gas, percent)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					&sqlitex.ExecOptions{Args: []any{game, id, sc.X, sc.Y, sc.Z, turn, seq, pl.Orbit, slot, gas, pl.GasPercent[slot]}}); err != nil {
					return fmt.Errorf("write planet scan gas %d orbit %d slot %d: %w", seq, pl.Orbit, slot, err)
				}
			}
		}
	}
	for seq, wh := range w.WormholeDests {
		id, ok := ids.id[wh.SpeciesID]
		if !ok {
			return fmt.Errorf("wormhole disclosure %d names species %d, which has no species row", seq, wh.SpeciesID)
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_wormhole_dest
			(game_id, species_id, x, y, z, turn_no, seq, dest_x, dest_y, dest_z)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, id, wh.X, wh.Y, wh.Z, turn, seq, wh.DestX, wh.DestY, wh.DestZ}}); err != nil {
			return fmt.Errorf("write wormhole disclosure %d: %w", seq, err)
		}
	}
	return nil
}

// ErrTurnReleased is the error for writing to or discarding a turn that is released.
var ErrTurnReleased = errors.New("a released turn cannot be changed")

// WorldStore is the world of one game at one turn, implementing store.Store.
type WorldStore struct {
	db   *DB
	game int64
	turn int
}

// WorldStore returns the store.Store for one game at one turn.
func (s *DB) WorldStore(gameID int64, turnNo int) *WorldStore {
	return &WorldStore{db: s, game: gameID, turn: turnNo}
}

// LoadWorld reads the World as of the store's turn.
func (ws *WorldStore) LoadWorld(ctx context.Context, _ string) (*model.World, error) {
	conn, err := ws.db.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer ws.db.pool.Put(conn)
	return loadWorld(conn, ws.game, ws.turn)
}

// IngestWorld makes w the state as of the store's turn, which must be open.
// Every species of w needs a species row with its number.
func (ws *WorldStore) IngestWorld(ctx context.Context, _ string, w *model.World) error {
	conn, err := ws.db.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer ws.db.pool.Put(conn)
	return saveWorld(conn, ws.game, ws.turn, w)
}

// Close does nothing: the database stays open for its other users.
func (ws *WorldStore) Close() error { return nil }

// DiscardTurn deletes the open turn's candidate rows from every world table
// and marks any active turn_run for that turn inactive. It refuses a released
// turn.
func (s *DB) DiscardTurn(ctx context.Context, gameID int64, turnNo int) (err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	released, err := turnReleased(conn, gameID, turnNo)
	if err != nil {
		return err
	}
	if released {
		return fmt.Errorf("turn %d of game %d is released: %w", turnNo, gameID, ErrTurnReleased)
	}
	if err := deleteTurnRows(conn, gameID, turnNo); err != nil {
		return err
	}
	return sqlitex.Execute(conn, `UPDATE turn_run SET is_active = 0 WHERE game_id = ? AND turn_no = ? AND is_active = 1`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo}})
}

// SaveReport stores a rendered turn report for a species on an open turn.
func (s *DB) SaveReport(ctx context.Context, gameID int64, turnNo, speciesNo int, body []byte) (err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	released, err := turnReleased(conn, gameID, turnNo)
	if err != nil {
		return err
	}
	if released {
		return fmt.Errorf("turn %d of game %d is released: %w", turnNo, gameID, ErrTurnReleased)
	}
	ids, err := readSpeciesIDs(conn, gameID)
	if err != nil {
		return err
	}
	spID, ok := ids.id[speciesNo]
	if !ok {
		return fmt.Errorf("game %d has no species %d: %w", gameID, speciesNo, cerrs.ErrNotExist)
	}
	return sqlitex.Execute(conn,
		`INSERT OR REPLACE INTO world_report (game_id, turn_no, species_id, body) VALUES (?, ?, ?, ?)`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo, spID, body}})
}

// Report returns the stored rendered report for a species at a turn.
func (s *DB) Report(ctx context.Context, gameID int64, turnNo, speciesNo int) ([]byte, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	var body []byte
	found := false
	err = sqlitex.Execute(conn, `SELECT r.body FROM world_report r
		JOIN species s ON s.game_id = r.game_id AND s.id = r.species_id
		WHERE r.game_id = ? AND r.turn_no = ? AND s.species_no = ?`, &sqlitex.ExecOptions{
		Args: []any{gameID, turnNo, speciesNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			found = true
			body = make([]byte, stmt.ColumnLen(0))
			stmt.ColumnBytes(0, body)
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("no stored report for game %d turn %d species %d: %w", gameID, turnNo, speciesNo, cerrs.ErrNotExist)
	}
	return body, nil
}
