package db

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// loadVisits derives System.VisitedBy from the game's visit events up to and
// including turn, and loads turn's own events into w.SystemVisits so that a
// later phase of the turn keeps them.
func loadVisits(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) error {
	systems := make(map[[3]int]*model.System, len(w.Systems))
	for _, s := range w.Systems {
		systems[[3]int{s.X, s.Y, s.Z}] = s
	}
	return sqlitex.Execute(conn, `SELECT species_id, x, y, z, turn_no, seq, source
		FROM knowledge_system_visit WHERE game_id = ? AND turn_no <= ? ORDER BY turn_no, seq`, &sqlitex.ExecOptions{
		Args: []any{game, turn},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			no, ok := ids.no[stmt.ColumnInt64(0)]
			if !ok {
				return fmt.Errorf("a system visit names species row %d, which has no species number", stmt.ColumnInt64(0))
			}
			x, y, z := stmt.ColumnInt(1), stmt.ColumnInt(2), stmt.ColumnInt(3)
			s := systems[[3]int{x, y, z}]
			if s == nil {
				return fmt.Errorf("a system visit of species %d names %d %d %d, which is not a star of the game", no, x, y, z)
			}
			model.SetSpeciesBit(&s.VisitedBy, no)
			if stmt.ColumnInt(4) == turn {
				w.SystemVisits = append(w.SystemVisits, model.SystemVisit{
					SpeciesID: no, X: x, Y: y, Z: z, Turn: turn, Seq: stmt.ColumnInt(5),
					Source: model.VisitSource(stmt.ColumnText(6)),
				})
			}
			return nil
		},
	})
}

// writeVisits writes turn's visit events from w.SystemVisits, then checks
// that every System.VisitedBy bit in w is explained by a visit event of turn
// or an earlier one, and that every such event has its bit. A bit set
// without World.RecordVisit is an engine bug that would be lost on the next
// load, so it is refused.
func writeVisits(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) error {
	for seq, v := range w.SystemVisits {
		id, ok := ids.id[v.SpeciesID]
		if !ok {
			return fmt.Errorf("system visit %d names species %d, which has no species row", seq, v.SpeciesID)
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_system_visit
			(game_id, species_id, x, y, z, turn_no, seq, source) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, id, v.X, v.Y, v.Z, turn, seq, string(v.Source)}}); err != nil {
			return fmt.Errorf("write system visit %d (species %d at %d %d %d): %w", seq, v.SpeciesID, v.X, v.Y, v.Z, err)
		}
	}

	type visit struct{ sp, x, y, z int }
	recorded := map[visit]bool{}
	err := sqlitex.Execute(conn, `SELECT species_id, x, y, z FROM knowledge_system_visit WHERE game_id = ? AND turn_no <= ?`,
		&sqlitex.ExecOptions{
			Args: []any{game, turn},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				recorded[visit{ids.no[stmt.ColumnInt64(0)], stmt.ColumnInt(1), stmt.ColumnInt(2), stmt.ColumnInt(3)}] = true
				return nil
			},
		})
	if err != nil {
		return err
	}
	for _, s := range w.Systems {
		for _, sp := range w.Species {
			v := visit{sp.ID, s.X, s.Y, s.Z}
			switch set := model.ContactBit(s.VisitedBy, sp.ID-1); {
			case set && !recorded[v]:
				return fmt.Errorf("species %d has visited %d %d %d with no visit event: set VisitedBy with World.RecordVisit", sp.ID, s.X, s.Y, s.Z)
			case !set && recorded[v]:
				return fmt.Errorf("species %d has a visit event for %d %d %d but its VisitedBy bit is clear", sp.ID, s.X, s.Y, s.Z)
			}
			delete(recorded, v)
		}
	}
	for v := range recorded {
		return fmt.Errorf("a visit event of species %d names %d %d %d, which is not in the world being saved", v.sp, v.x, v.y, v.z)
	}
	return nil
}

// SystemVisits returns the systems speciesNo has visited with turn_no <=
// turnNo, each with the turn of its first visit, ordered by (x, y, z).
func (s *DB) SystemVisits(ctx context.Context, gameID int64, speciesNo, turnNo int) ([]model.SystemVisit, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	spID, ok, err := speciesRowID(conn, gameID, speciesNo)
	if err != nil || !ok {
		return nil, err
	}
	var out []model.SystemVisit
	err = sqlitex.Execute(conn, `SELECT x, y, z, turn_no, seq, source FROM knowledge_system_visit
		WHERE game_id = ? AND species_id = ? AND turn_no <= ? ORDER BY x, y, z`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, turnNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			out = append(out, model.SystemVisit{
				SpeciesID: speciesNo,
				X:         stmt.ColumnInt(0), Y: stmt.ColumnInt(1), Z: stmt.ColumnInt(2),
				Turn: stmt.ColumnInt(3), Seq: stmt.ColumnInt(4), Source: model.VisitSource(stmt.ColumnText(5)),
			})
			return nil
		},
	})
	return out, err
}

// SystemVisits returns the systems speciesNo has visited with turn_no <=
// turnNo, each with the turn of its first visit, ordered by (x, y, z).
func (ks *KnowledgeStore) SystemVisits(ctx context.Context, speciesNo, turnNo int) ([]model.SystemVisit, error) {
	return ks.db.SystemVisits(ctx, ks.game, speciesNo, turnNo)
}
