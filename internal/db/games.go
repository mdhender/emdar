package db

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mdhender/emdar/internal/cerrs"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// GameState represents the lifecycle state of a game.
type GameState string

const (
	GameSetup    GameState = "setup"
	GameActive   GameState = "active"
	GamePaused   GameState = "paused"
	GameEnded    GameState = "ended"
	GameArchived GameState = "archived"
	GameDeleted  GameState = "deleted"
)

const (
	MaxGameName = 80
	MaxGameDesc = 4000
)

// Game describes a game in the database registry.
type Game struct {
	ID              int64
	Name            string
	Description     string
	State           GameState
	Seed            uint64
	IsActive        bool
	CreatedAt       time.Time
	OpenTurn        int
	HasOpenTurn     bool
	ReleasedTurn    int
	HasReleasedTurn bool
	HasGalaxy       bool
	SpeciesCount    int
}

// Turn describes one turn of a game.
type Turn struct {
	GameID     int64
	TurnNo     int
	ReleasedAt time.Time
	Released   bool
}

// SpeciesRow describes a species anchor row in a game.
type SpeciesRow struct {
	ID        int64
	GameID    int64
	SpeciesNo int
	CreatedAt time.Time
}

// TurnRun describes a turn processing run.
type TurnRun struct {
	GameID        int64
	TurnNo        int
	RunNo         int
	Seed          uint64
	EngineVersion string
	IsActive      bool
	StartedAt     time.Time
	EndedAt       time.Time
	Finished      bool
}

// nowUTC returns the current UTC time formatted as RFC 3339.
func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// randomSeed returns a random non-zero uint64 seed.
func randomSeed() uint64 {
	var b [8]byte
	for {
		_, _ = rand.Read(b[:])
		if s := binary.LittleEndian.Uint64(b[:]); s != 0 {
			return s
		}
	}
}

// CreateGame creates a new game in setup state and opens turn 0 for it.
// If seed is 0, a random seed is generated.
func (s *DB) CreateGame(ctx context.Context, name, description string, seed uint64) (g *Game, err error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxGameName {
		return nil, fmt.Errorf("game name must be 1..%d characters", MaxGameName)
	}
	if utf8.RuneCountInString(description) > MaxGameDesc {
		return nil, fmt.Errorf("game description must be at most %d characters", MaxGameDesc)
	}
	if seed == 0 {
		seed = randomSeed()
	}

	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	now := nowUTC()
	err = sqlitex.Execute(conn,
		`INSERT INTO game (name, description, state, seed, is_active, created_at) VALUES (?, ?, ?, ?, 1, ?)`,
		&sqlitex.ExecOptions{Args: []any{name, description, string(GameSetup), strconv.FormatUint(seed, 10), now}})
	if err != nil {
		if sqlite.ErrCode(err) == sqlite.ResultConstraintUnique {
			return nil, fmt.Errorf("game %q: %w", name, cerrs.ErrExists)
		}
		return nil, err
	}
	gameID := conn.LastInsertRowID()

	if err := sqlitex.Execute(conn,
		`INSERT INTO turn (game_id, turn_no, released_at) VALUES (?, 0, NULL)`,
		&sqlitex.ExecOptions{Args: []any{gameID}}); err != nil {
		return nil, err
	}

	return loadGame(conn, gameID)
}

// Game returns the game with the given ID.
func (s *DB) Game(ctx context.Context, gameID int64) (*Game, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)
	return loadGame(conn, gameID)
}

// GameByName returns the active game with the given name (case-insensitive).
func (s *DB) GameByName(ctx context.Context, name string) (*Game, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	var id int64
	found := false
	err = sqlitex.Execute(conn, `SELECT id FROM game WHERE name = ? COLLATE NOCASE AND is_active = 1`, &sqlitex.ExecOptions{
		Args: []any{strings.TrimSpace(name)},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			found = true
			id = stmt.ColumnInt64(0)
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("game %q: %w", name, cerrs.ErrNotExist)
	}
	return loadGame(conn, id)
}

// ResolveGame looks up an active game by numeric ID or by name.
func (s *DB) ResolveGame(ctx context.Context, idOrName string) (*Game, error) {
	idOrName = strings.TrimSpace(idOrName)
	if idOrName == "" {
		return nil, errors.New("game id or name is required")
	}
	if id, err := strconv.ParseInt(idOrName, 10, 64); err == nil && id > 0 {
		g, err := s.Game(ctx, id)
		if err == nil && g.IsActive {
			return g, nil
		}
		if err != nil && !errors.Is(err, cerrs.ErrNotExist) {
			return nil, err
		}
	}
	return s.GameByName(ctx, idOrName)
}

// Games returns all active games ordered by ID.
func (s *DB) Games(ctx context.Context) ([]*Game, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	var ids []int64
	err = sqlitex.Execute(conn, `SELECT id FROM game WHERE is_active = 1 ORDER BY id`, &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error {
			ids = append(ids, stmt.ColumnInt64(0))
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	out := make([]*Game, 0, len(ids))
	for _, id := range ids {
		g, err := loadGame(conn, id)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, nil
}

// DeleteGame soft-deletes a game by marking is_active = 0 and state = deleted.
func (s *DB) DeleteGame(ctx context.Context, gameID int64) (err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	if _, err := loadGame(conn, gameID); err != nil {
		return err
	}
	return sqlitex.Execute(conn, `UPDATE game SET is_active = 0, state = ? WHERE id = ?`,
		&sqlitex.ExecOptions{Args: []any{string(GameDeleted), gameID}})
}

// RemoveGame permanently removes a soft-deleted game and all its cascaded rows.
func (s *DB) RemoveGame(ctx context.Context, gameID int64) (err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	g, err := loadGame(conn, gameID)
	if err != nil {
		return err
	}
	if g.IsActive {
		return fmt.Errorf("game %d must be deleted before it can be removed", gameID)
	}
	return sqlitex.Execute(conn, `DELETE FROM game WHERE id = ?`, &sqlitex.ExecOptions{Args: []any{gameID}})
}

func loadGame(conn *sqlite.Conn, gameID int64) (*Game, error) {
	var g *Game
	err := sqlitex.Execute(conn,
		`SELECT id, name, description, state, seed, is_active, created_at FROM game WHERE id = ?`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				seed, _ := strconv.ParseUint(stmt.ColumnText(4), 10, 64)
				createdAt, _ := time.Parse(time.RFC3339, stmt.ColumnText(6))
				g = &Game{
					ID:          stmt.ColumnInt64(0),
					Name:        stmt.ColumnText(1),
					Description: stmt.ColumnText(2),
					State:       GameState(stmt.ColumnText(3)),
					Seed:        seed,
					IsActive:    stmt.ColumnInt(5) != 0,
					CreatedAt:   createdAt,
				}
				return nil
			},
		})
	if err != nil {
		return nil, err
	}
	if g == nil {
		return nil, fmt.Errorf("game %d: %w", gameID, cerrs.ErrNotExist)
	}

	if err := sqlitex.Execute(conn,
		`SELECT turn_no FROM turn WHERE game_id = ? AND released_at IS NULL`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				g.OpenTurn = stmt.ColumnInt(0)
				g.HasOpenTurn = true
				return nil
			},
		}); err != nil {
		return nil, err
	}

	if err := sqlitex.Execute(conn,
		`SELECT MAX(turn_no) FROM turn WHERE game_id = ? AND released_at IS NOT NULL`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				if stmt.ColumnType(0) != sqlite.TypeNull {
					g.ReleasedTurn = stmt.ColumnInt(0)
					g.HasReleasedTurn = true
				}
				return nil
			},
		}); err != nil {
		return nil, err
	}

	if err := sqlitex.Execute(conn,
		`SELECT EXISTS(SELECT 1 FROM world_system WHERE game_id = ?)`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				g.HasGalaxy = stmt.ColumnBool(0)
				return nil
			},
		}); err != nil {
		return nil, err
	}

	if err := sqlitex.Execute(conn,
		`SELECT COUNT(*) FROM species WHERE game_id = ? AND species_no IS NOT NULL`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				g.SpeciesCount = stmt.ColumnInt(0)
				return nil
			},
		}); err != nil {
		return nil, err
	}

	return g, nil
}

// EnsureSpecies ensures a species anchor row exists for (gameID, speciesNo)
// and returns its generated id.
func (s *DB) EnsureSpecies(ctx context.Context, gameID int64, speciesNo int) (id int64, err error) {
	if speciesNo <= 0 {
		return 0, fmt.Errorf("species number must be positive, got %d", speciesNo)
	}
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return 0, err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	found := false
	err = sqlitex.Execute(conn, `SELECT id FROM species WHERE game_id = ? AND species_no = ?`, &sqlitex.ExecOptions{
		Args: []any{gameID, speciesNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			found = true
			id = stmt.ColumnInt64(0)
			return nil
		},
	})
	if err != nil || found {
		return id, err
	}
	err = sqlitex.Execute(conn, `INSERT INTO species (game_id, species_no, created_at) VALUES (?, ?, ?)`,
		&sqlitex.ExecOptions{Args: []any{gameID, speciesNo, nowUTC()}})
	if err != nil {
		return 0, err
	}
	return conn.LastInsertRowID(), nil
}

// Species returns all numbered species anchor rows of a game, ordered by species_no.
func (s *DB) Species(ctx context.Context, gameID int64) ([]SpeciesRow, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	var out []SpeciesRow
	err = sqlitex.Execute(conn,
		`SELECT id, game_id, species_no, created_at FROM species WHERE game_id = ? AND species_no IS NOT NULL ORDER BY species_no`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				t, _ := time.Parse(time.RFC3339, stmt.ColumnText(3))
				out = append(out, SpeciesRow{
					ID:        stmt.ColumnInt64(0),
					GameID:    stmt.ColumnInt64(1),
					SpeciesNo: stmt.ColumnInt(2),
					CreatedAt: t,
				})
				return nil
			},
		})
	return out, err
}

// Turns returns all turns of a game ordered by turn_no.
func (s *DB) Turns(ctx context.Context, gameID int64) ([]Turn, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	var out []Turn
	err = sqlitex.Execute(conn,
		`SELECT game_id, turn_no, released_at FROM turn WHERE game_id = ? ORDER BY turn_no`,
		&sqlitex.ExecOptions{
			Args: []any{gameID},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				tr := Turn{
					GameID: stmt.ColumnInt64(0),
					TurnNo: stmt.ColumnInt(1),
				}
				if stmt.ColumnType(2) != sqlite.TypeNull {
					tr.Released = true
					tr.ReleasedAt, _ = time.Parse(time.RFC3339, stmt.ColumnText(2))
				}
				out = append(out, tr)
				return nil
			},
		})
	return out, err
}

// ReleaseTurn marks turnNo released and opens turnNo+1. If turnNo is 0 and
// the game is in setup state, it advances the game state to active.
func (s *DB) ReleaseTurn(ctx context.Context, gameID int64, turnNo int) (err error) {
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
		return fmt.Errorf("turn %d of game %d is already released: %w", turnNo, gameID, ErrTurnReleased)
	}
	if err := sqlitex.Execute(conn, `UPDATE turn SET released_at = ? WHERE game_id = ? AND turn_no = ?`,
		&sqlitex.ExecOptions{Args: []any{nowUTC(), gameID, turnNo}}); err != nil {
		return err
	}
	if err := sqlitex.Execute(conn, `INSERT INTO turn (game_id, turn_no, released_at) VALUES (?, ?, NULL)`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo + 1}}); err != nil {
		return err
	}
	if turnNo == 0 {
		if err := sqlitex.Execute(conn, `UPDATE game SET state = ? WHERE id = ? AND state = ?`,
			&sqlitex.ExecOptions{Args: []any{string(GameActive), gameID, string(GameSetup)}}); err != nil {
			return err
		}
	}
	return nil
}

// SubmitOrders stores a new orders revision for a species on an open turn and
// returns the assigned revision number.
func (s *DB) SubmitOrders(ctx context.Context, gameID int64, turnNo, speciesNo int, body []byte) (rev int, err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return 0, err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	released, err := turnReleased(conn, gameID, turnNo)
	if err != nil {
		return 0, err
	}
	if released {
		return 0, fmt.Errorf("turn %d of game %d is released: %w", turnNo, gameID, ErrTurnReleased)
	}
	ids, err := readSpeciesIDs(conn, gameID)
	if err != nil {
		return 0, err
	}
	spID, ok := ids.id[speciesNo]
	if !ok {
		return 0, fmt.Errorf("game %d has no species %d: %w", gameID, speciesNo, cerrs.ErrNotExist)
	}
	nextRev := 1
	err = sqlitex.Execute(conn,
		`SELECT COALESCE(MAX(revision_no), 0) + 1 FROM orders_revision WHERE game_id = ? AND turn_no = ? AND species_id = ?`,
		&sqlitex.ExecOptions{
			Args:       []any{gameID, turnNo, spID},
			ResultFunc: func(stmt *sqlite.Stmt) error { nextRev = stmt.ColumnInt(0); return nil },
		})
	if err != nil {
		return 0, err
	}
	err = sqlitex.Execute(conn,
		`INSERT INTO orders_revision (game_id, turn_no, species_id, revision_no, body, submitted_at, withdrawn_at)
		 VALUES (?, ?, ?, ?, ?, ?, NULL)`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo, spID, nextRev, body, nowUTC()}})
	return nextRev, err
}

// LatestOrders returns the latest non-withdrawn orders revision for each
// species on turnNo, keyed by species_no.
func (s *DB) LatestOrders(ctx context.Context, gameID int64, turnNo int) (map[int][]byte, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	out := map[int][]byte{}
	err = sqlitex.Execute(conn, `
		SELECT s.species_no, r.body, r.withdrawn_at
		FROM orders_revision r
		JOIN species s ON s.game_id = r.game_id AND s.id = r.species_id
		WHERE r.game_id = ?1 AND r.turn_no = ?2
		  AND r.revision_no = (
		    SELECT MAX(revision_no) FROM orders_revision
		    WHERE game_id = r.game_id AND turn_no = r.turn_no AND species_id = r.species_id
		  )
		ORDER BY s.species_no`, &sqlitex.ExecOptions{
		Args: []any{gameID, turnNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			if stmt.ColumnType(2) != sqlite.TypeNull {
				return nil
			}
			body := make([]byte, stmt.ColumnLen(1))
			stmt.ColumnBytes(1, body)
			out[stmt.ColumnInt(0)] = body
			return nil
		},
	})
	return out, err
}

// StartTurnRun creates a new active turn_run for an open turn, marking any
// prior active run for that turn inactive, and returns the assigned run_no.
func (s *DB) StartTurnRun(ctx context.Context, gameID int64, turnNo int, seed uint64, engineVersion string) (runNo int, err error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return 0, err
	}
	defer s.pool.Put(conn)
	defer sqlitex.Transaction(conn)(&err)

	released, err := turnReleased(conn, gameID, turnNo)
	if err != nil {
		return 0, err
	}
	if released {
		return 0, fmt.Errorf("turn %d of game %d is released: %w", turnNo, gameID, ErrTurnReleased)
	}
	if err := sqlitex.Execute(conn, `UPDATE turn_run SET is_active = 0 WHERE game_id = ? AND turn_no = ? AND is_active = 1`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo}}); err != nil {
		return 0, err
	}
	runNo = 1
	err = sqlitex.Execute(conn, `SELECT COALESCE(MAX(run_no), 0) + 1 FROM turn_run WHERE game_id = ? AND turn_no = ?`,
		&sqlitex.ExecOptions{
			Args:       []any{gameID, turnNo},
			ResultFunc: func(stmt *sqlite.Stmt) error { runNo = stmt.ColumnInt(0); return nil },
		})
	if err != nil {
		return 0, err
	}
	err = sqlitex.Execute(conn,
		`INSERT INTO turn_run (game_id, turn_no, run_no, seed, engine_version, is_active, started_at, ended_at)
		 VALUES (?, ?, ?, ?, ?, 1, ?, NULL)`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo, runNo, strconv.FormatUint(seed, 10), engineVersion, nowUTC()}})
	return runNo, err
}

// RecordTurnRunStep records a completed step of a turn run.
func (s *DB) RecordTurnRunStep(ctx context.Context, gameID int64, turnNo, runNo, seq int, name string, output []byte, stepErr string) error {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	now := nowUTC()
	if output == nil {
		output = []byte{}
	}
	return sqlitex.Execute(conn,
		`INSERT INTO turn_run_step (game_id, turn_no, run_no, seq, name, output, error, started_at, ended_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		&sqlitex.ExecOptions{Args: []any{gameID, turnNo, runNo, seq, name, output, stepErr, now, now}})
}

// FinishTurnRun marks a turn run ended. If failed is true, it also marks the
// run inactive.
func (s *DB) FinishTurnRun(ctx context.Context, gameID int64, turnNo, runNo int, failed bool) error {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return err
	}
	defer s.pool.Put(conn)
	isActive := 1
	if failed {
		isActive = 0
	}
	return sqlitex.Execute(conn,
		`UPDATE turn_run SET ended_at = ?, is_active = ? WHERE game_id = ? AND turn_no = ? AND run_no = ?`,
		&sqlitex.ExecOptions{Args: []any{nowUTC(), isActive, gameID, turnNo, runNo}})
}
