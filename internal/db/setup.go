package db

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite/sqlitex"
)

// SaveSetup replaces a game's setup with w in one transaction: the species
// anchor rows, the fixed tables and turn 0's world rows. Species numbered
// 1..len(w.Species) get anchors, and anchors numbered past them, left by an
// earlier setup, are removed. Turn 0 must be open. Either all of it is
// saved or none of it is, so a setup that fails before calling SaveSetup
// leaves the game as it was (#1).
func (s *DB) SaveSetup(ctx context.Context, gameID int64, w *model.World) (err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	released, err := turnReleased(conn, gameID, 0)
	if err != nil {
		return err
	}
	if released {
		return fmt.Errorf("turn 0 of game %d is released: %w", gameID, ErrTurnReleased)
	}
	n := len(w.Species)
	for i, sp := range w.Species {
		if sp.ID != i+1 {
			return fmt.Errorf("species %d of the setup is numbered %d", i+1, sp.ID)
		}
	}
	now := nowUTC()
	for spNo := 1; spNo <= n; spNo++ {
		if err := sqlitex.Execute(conn,
			`INSERT INTO species (game_id, species_no, created_at) VALUES (?, ?, ?)
			 ON CONFLICT (game_id, species_no) DO NOTHING`,
			&sqlitex.ExecOptions{Args: []any{gameID, spNo, now}}); err != nil {
			return err
		}
	}
	if err := writeWorld(conn, gameID, 0, w); err != nil {
		return err
	}
	// writeWorld deleted turn 0's rows, which are the only rows a species
	// past n could have while turn 0 is open.
	return sqlitex.Execute(conn, `DELETE FROM species WHERE game_id = ? AND species_no > ?`,
		&sqlitex.ExecOptions{Args: []any{gameID, n}})
}
