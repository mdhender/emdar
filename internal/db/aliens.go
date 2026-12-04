package db

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

const alienColonyCols = `species_id, turn_no, seq, source, x, y, z, pn, alien_id, alien_name, name, kind,
	econ_base, has_econ_base, shared, pds, shipyards, hidden`

const alienShipCols = `species_id, turn_no, seq, source, x, y, z, alien_id, alien_name, distorted, distorted_no,
	name, designation, class, tonnage, ship_type, status, pn, age, age_known, gts`

// readAlienColonies runs a query selecting alienColonyCols and returns its
// rows as observations.
func readAlienColonies(conn *sqlite.Conn, ids speciesIDs, query string, args ...any) ([]model.AlienColonySeen, error) {
	var out []model.AlienColonySeen
	err := sqlitex.Execute(conn, query, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			sp, ok1 := ids.no[stmt.ColumnInt64(0)]
			alien, ok2 := ids.no[stmt.ColumnInt64(8)]
			if !ok1 || !ok2 {
				return fmt.Errorf("an alien colony observation names species rows %d and %d, which do not both have numbers",
					stmt.ColumnInt64(0), stmt.ColumnInt64(8))
			}
			out = append(out, model.AlienColonySeen{
				SpeciesID: sp, Turn: stmt.ColumnInt(1), Seq: stmt.ColumnInt(2), Source: model.ObservationSource(stmt.ColumnText(3)),
				X: stmt.ColumnInt(4), Y: stmt.ColumnInt(5), Z: stmt.ColumnInt(6), PN: stmt.ColumnInt(7),
				AlienID: alien, AlienName: stmt.ColumnText(9), Name: stmt.ColumnText(10), Kind: stmt.ColumnText(11),
				EconBase: stmt.ColumnInt(12), HasEconBase: stmt.ColumnInt(13) != 0, Shared: stmt.ColumnInt(14) != 0,
				PDs: stmt.ColumnInt(15), Shipyards: stmt.ColumnInt(16), Hidden: stmt.ColumnInt(17) != 0,
			})
			return nil
		},
	})
	return out, err
}

// readAlienShips runs a query selecting alienShipCols and returns its rows
// as observations.
func readAlienShips(conn *sqlite.Conn, ids speciesIDs, query string, args ...any) ([]model.AlienShipSeen, error) {
	var out []model.AlienShipSeen
	err := sqlitex.Execute(conn, query, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			sp, ok1 := ids.no[stmt.ColumnInt64(0)]
			alien, ok2 := ids.no[stmt.ColumnInt64(7)]
			if !ok1 || !ok2 {
				return fmt.Errorf("an alien ship observation names species rows %d and %d, which do not both have numbers",
					stmt.ColumnInt64(0), stmt.ColumnInt64(7))
			}
			out = append(out, model.AlienShipSeen{
				SpeciesID: sp, Turn: stmt.ColumnInt(1), Seq: stmt.ColumnInt(2), Source: model.ObservationSource(stmt.ColumnText(3)),
				X: stmt.ColumnInt(4), Y: stmt.ColumnInt(5), Z: stmt.ColumnInt(6),
				AlienID: alien, AlienName: stmt.ColumnText(8), Distorted: stmt.ColumnInt(9) != 0, DistortedNo: stmt.ColumnInt(10),
				Name: stmt.ColumnText(11), Designation: stmt.ColumnText(12),
				Class: stmt.ColumnInt(13), Tonnage: stmt.ColumnInt(14), ShipType: stmt.ColumnInt(15), Status: stmt.ColumnInt(16),
				PN: stmt.ColumnInt(17), Age: stmt.ColumnInt(18), AgeKnown: stmt.ColumnInt(19) != 0, GTs: stmt.ColumnInt(20),
			})
			return nil
		},
	})
	return out, err
}

// readTelescopeNotices runs a query selecting a notice's columns.
func readTelescopeNotices(conn *sqlite.Conn, ids speciesIDs, query string, args ...any) ([]model.TelescopeNotice, error) {
	var out []model.TelescopeNotice
	err := sqlitex.Execute(conn, query, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			sp, ok := ids.no[stmt.ColumnInt64(0)]
			if !ok {
				return fmt.Errorf("a telescope notice names species row %d, which has no species number", stmt.ColumnInt64(0))
			}
			out = append(out, model.TelescopeNotice{
				SpeciesID: sp, Turn: stmt.ColumnInt(1), Seq: stmt.ColumnInt(2), ShipName: stmt.ColumnText(3),
				X: stmt.ColumnInt(4), Y: stmt.ColumnInt(5), Z: stmt.ColumnInt(6),
			})
			return nil
		},
	})
	return out, err
}

const telescopeNoticeCols = `species_id, turn_no, seq, ship_name, x, y, z`

// loadAlienObservations loads a turn's alien observations and telescope
// notices into w, so that a later phase of the turn keeps them and the
// turn's reports can be rendered from them.
func loadAlienObservations(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) (err error) {
	if w.AlienColoniesSeen, err = readAlienColonies(conn, ids,
		`SELECT `+alienColonyCols+` FROM knowledge_alien_colony WHERE game_id = ? AND turn_no = ? ORDER BY seq`, game, turn); err != nil {
		return err
	}
	if w.AlienShipsSeen, err = readAlienShips(conn, ids,
		`SELECT `+alienShipCols+` FROM knowledge_alien_ship WHERE game_id = ? AND turn_no = ? ORDER BY seq`, game, turn); err != nil {
		return err
	}
	w.TelescopeNotices, err = readTelescopeNotices(conn, ids,
		`SELECT `+telescopeNoticeCols+` FROM knowledge_telescope_notice WHERE game_id = ? AND turn_no = ? ORDER BY seq`, game, turn)
	return err
}

// writeAlienObservations writes w's alien observations and telescope
// notices as turn's.
func writeAlienObservations(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) error {
	rowOf := func(what string, seq, speciesNo int) (int64, error) {
		id, ok := ids.id[speciesNo]
		if !ok {
			return 0, fmt.Errorf("%s %d names species %d, which has no species row", what, seq, speciesNo)
		}
		return id, nil
	}
	for _, c := range w.AlienColoniesSeen {
		sp, err := rowOf("alien colony observation", c.Seq, c.SpeciesID)
		if err != nil {
			return err
		}
		alien, err := rowOf("alien colony observation", c.Seq, c.AlienID)
		if err != nil {
			return err
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_alien_colony (game_id, `+alienColonyCols+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, &sqlitex.ExecOptions{Args: []any{
			game, sp, turn, c.Seq, string(c.Source), c.X, c.Y, c.Z, c.PN, alien, c.AlienName, c.Name, c.Kind,
			c.EconBase, flag(c.HasEconBase), flag(c.Shared), c.PDs, c.Shipyards, flag(c.Hidden),
		}}); err != nil {
			return fmt.Errorf("write alien colony observation %d: %w", c.Seq, err)
		}
	}
	for _, sh := range w.AlienShipsSeen {
		sp, err := rowOf("alien ship observation", sh.Seq, sh.SpeciesID)
		if err != nil {
			return err
		}
		alien, err := rowOf("alien ship observation", sh.Seq, sh.AlienID)
		if err != nil {
			return err
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_alien_ship (game_id, `+alienShipCols+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, &sqlitex.ExecOptions{Args: []any{
			game, sp, turn, sh.Seq, string(sh.Source), sh.X, sh.Y, sh.Z, alien, sh.AlienName, flag(sh.Distorted), sh.DistortedNo,
			sh.Name, sh.Designation, sh.Class, sh.Tonnage, sh.ShipType, sh.Status, sh.PN, sh.Age, flag(sh.AgeKnown), sh.GTs,
		}}); err != nil {
			return fmt.Errorf("write alien ship observation %d: %w", sh.Seq, err)
		}
	}
	for _, n := range w.TelescopeNotices {
		sp, err := rowOf("telescope notice", n.Seq, n.SpeciesID)
		if err != nil {
			return err
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_telescope_notice (game_id, `+telescopeNoticeCols+`)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, &sqlitex.ExecOptions{Args: []any{
			game, sp, turn, n.Seq, n.ShipName, n.X, n.Y, n.Z,
		}}); err != nil {
			return fmt.Errorf("write telescope notice %d: %w", n.Seq, err)
		}
	}
	return nil
}

// AlienObservations returns what speciesNo observed of aliens in turn turnNo
// (that turn only) by src, colonies and ships each in sequence order.
func (s *DB) AlienObservations(ctx context.Context, gameID int64, speciesNo, turnNo int, src model.ObservationSource) ([]model.AlienColonySeen, []model.AlienShipSeen, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer s.pool.Put(conn)
	ids, err := readSpeciesIDs(conn, gameID)
	if err != nil {
		return nil, nil, err
	}
	spID, ok := ids.id[speciesNo]
	if !ok {
		return nil, nil, nil
	}
	const where = ` WHERE game_id = ? AND species_id = ? AND turn_no = ? AND source = ? ORDER BY seq`
	cols, err := readAlienColonies(conn, ids, `SELECT `+alienColonyCols+` FROM knowledge_alien_colony`+where, gameID, spID, turnNo, string(src))
	if err != nil {
		return nil, nil, err
	}
	ships, err := readAlienShips(conn, ids, `SELECT `+alienShipCols+` FROM knowledge_alien_ship`+where, gameID, spID, turnNo, string(src))
	return cols, ships, err
}

// TelescopeNotices returns the telescope detection notices speciesNo was
// given in turn turnNo (that turn only), in sequence order.
func (s *DB) TelescopeNotices(ctx context.Context, gameID int64, speciesNo, turnNo int) ([]model.TelescopeNotice, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)
	ids, err := readSpeciesIDs(conn, gameID)
	if err != nil {
		return nil, err
	}
	spID, ok := ids.id[speciesNo]
	if !ok {
		return nil, nil
	}
	return readTelescopeNotices(conn, ids, `SELECT `+telescopeNoticeCols+` FROM knowledge_telescope_notice
		WHERE game_id = ? AND species_id = ? AND turn_no = ? ORDER BY seq`, gameID, spID, turnNo)
}

// AlienObservations returns what speciesNo observed of aliens in turn
// turnNo by src.
func (ks *KnowledgeStore) AlienObservations(ctx context.Context, speciesNo, turnNo int, src model.ObservationSource) ([]model.AlienColonySeen, []model.AlienShipSeen, error) {
	return ks.db.AlienObservations(ctx, ks.game, speciesNo, turnNo, src)
}

// TelescopeNotices returns the telescope detection notices speciesNo was
// given in turn turnNo.
func (ks *KnowledgeStore) TelescopeNotices(ctx context.Context, speciesNo, turnNo int) ([]model.TelescopeNotice, error) {
	return ks.db.TelescopeNotices(ctx, ks.game, speciesNo, turnNo)
}
