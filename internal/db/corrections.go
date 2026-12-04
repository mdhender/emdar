package db

// Gamemaster corrections: changes to a species that a run of the turn makes
// before its first phase. They live in turn_correction, not in the world
// tables, so discarding a candidate keeps them and every rerun reapplies
// them. See docs/temporal-data.md.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mdhender/emdar/internal/cerrs"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// Correction is one gamemaster correction: field of species SpeciesNo set to
// Value when turn TurnNo runs.
type Correction struct {
	ID        int64
	GameID    int64
	TurnNo    int
	SpeciesNo int
	Field     string
	Value     string
	IsActive  bool
	CreatedAt time.Time
}

// CorrectionField is one field and value of a correction to add.
type CorrectionField struct {
	Field string
	Value string
}

// openCorrectableTurn returns an error unless turnNo is an open turn after
// turn 0 of the game. Turn 0 is setup, which no run applies corrections to.
func openCorrectableTurn(conn *sqlite.Conn, gameID int64, turnNo int) error {
	if turnNo < 1 {
		return fmt.Errorf("turn %d of game %d: corrections apply from turn 1", turnNo, gameID)
	}
	released, err := turnReleased(conn, gameID, turnNo)
	if err != nil {
		return err
	}
	if released {
		return fmt.Errorf("turn %d of game %d is released: %w", turnNo, gameID, ErrTurnReleased)
	}
	return nil
}

// AddCorrections stores the fields as active corrections of species speciesNo
// for the open turn turnNo, in the order given, and returns their ids. It
// stores them as given: checking that the engine accepts them is the
// caller's job.
func (s *DB) AddCorrections(ctx context.Context, gameID int64, turnNo, speciesNo int, fields []CorrectionField) (ids []int64, err error) {
	if len(fields) == 0 {
		return nil, errors.New("no fields to correct")
	}
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	if err := openCorrectableTurn(conn, gameID, turnNo); err != nil {
		return nil, err
	}
	spIDs, err := readSpeciesIDs(conn, gameID)
	if err != nil {
		return nil, err
	}
	spID, ok := spIDs.id[speciesNo]
	if !ok {
		return nil, fmt.Errorf("game %d has no species %d: %w", gameID, speciesNo, cerrs.ErrNotExist)
	}
	now := nowUTC()
	for _, f := range fields {
		field := strings.TrimSpace(f.Field)
		if field == "" {
			return nil, errors.New("correction field is empty")
		}
		if err := sqlitex.Execute(conn,
			`INSERT INTO turn_correction (game_id, turn_no, species_id, field, value, is_active, created_at)
			 VALUES (?, ?, ?, ?, ?, 1, ?)`,
			&sqlitex.ExecOptions{Args: []any{gameID, turnNo, spID, field, f.Value, now}}); err != nil {
			return nil, err
		}
		ids = append(ids, conn.LastInsertRowID())
	}
	return ids, nil
}

// Corrections returns the corrections of a turn in id order, which is the
// order a run applies them in. With activeOnly it leaves out withdrawn ones.
func (s *DB) Corrections(ctx context.Context, gameID int64, turnNo int, activeOnly bool) ([]Correction, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	var out []Correction
	err = sqlitex.Execute(conn, `
		SELECT c.id, c.game_id, c.turn_no, s.species_no, c.field, c.value, c.is_active, c.created_at
		  FROM turn_correction c
		  JOIN species s ON s.game_id = c.game_id AND s.id = c.species_id
		 WHERE c.game_id = ?1 AND c.turn_no = ?2 AND (?3 = 0 OR c.is_active = 1)
		 ORDER BY c.id`, &sqlitex.ExecOptions{
		Args: []any{gameID, turnNo, flag(activeOnly)},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			createdAt, _ := time.Parse(time.RFC3339, stmt.ColumnText(7))
			out = append(out, Correction{
				ID:        stmt.ColumnInt64(0),
				GameID:    stmt.ColumnInt64(1),
				TurnNo:    stmt.ColumnInt(2),
				SpeciesNo: stmt.ColumnInt(3),
				Field:     stmt.ColumnText(4),
				Value:     stmt.ColumnText(5),
				IsActive:  stmt.ColumnBool(6),
				CreatedAt: createdAt,
			})
			return nil
		},
	})
	return out, err
}

// WithdrawCorrection marks a correction of an open turn inactive, so later
// runs of the turn leave it out, and returns its turn. A candidate already
// run keeps the correction until the turn is run again.
func (s *DB) WithdrawCorrection(ctx context.Context, gameID, id int64) (turnNo int, err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return 0, err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	active, found := false, false
	if err := sqlitex.Execute(conn, `SELECT turn_no, is_active FROM turn_correction WHERE game_id = ? AND id = ?`,
		&sqlitex.ExecOptions{
			Args: []any{gameID, id},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				found = true
				turnNo, active = stmt.ColumnInt(0), stmt.ColumnBool(1)
				return nil
			},
		}); err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("game %d has no correction %d: %w", gameID, id, cerrs.ErrNotExist)
	}
	if err := openCorrectableTurn(conn, gameID, turnNo); err != nil {
		return 0, err
	}
	if !active {
		return 0, fmt.Errorf("correction %d of game %d is already withdrawn", id, gameID)
	}
	return turnNo, sqlitex.Execute(conn, `UPDATE turn_correction SET is_active = 0 WHERE game_id = ? AND id = ?`,
		&sqlitex.ExecOptions{Args: []any{gameID, id}})
}
