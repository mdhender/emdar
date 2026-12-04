package db

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// KnowledgeStore reads a game's species-scoped knowledge observations without
// hydrating a full model.World.
type KnowledgeStore struct {
	db   *DB
	game int64
}

// KnowledgeStore returns a KnowledgeStore bound to gameID.
func (s *DB) KnowledgeStore(gameID int64) *KnowledgeStore {
	return &KnowledgeStore{db: s, game: gameID}
}

// LatestSystemScan returns speciesNo's latest scan observation of (x, y, z)
// recorded on or before turnNo.
func (ks *KnowledgeStore) LatestSystemScan(ctx context.Context, speciesNo, x, y, z, turnNo int) (model.SystemScan, bool, error) {
	return ks.db.LatestSystemScan(ctx, ks.game, speciesNo, x, y, z, turnNo)
}

// LatestSystemScans returns speciesNo's latest scan observation for every
// system it has scanned on or before turnNo, ordered by (x, y, z).
func (ks *KnowledgeStore) LatestSystemScans(ctx context.Context, speciesNo, turnNo int) ([]model.SystemScan, error) {
	return ks.db.LatestSystemScans(ctx, ks.game, speciesNo, turnNo)
}

// LatestWormholeDests returns speciesNo's latest revealed wormhole destination
// for every system whose wormhole it has traversed on or before turnNo,
// ordered by (x, y, z).
func (ks *KnowledgeStore) LatestWormholeDests(ctx context.Context, speciesNo, turnNo int) ([]model.WormholeDest, error) {
	return ks.db.LatestWormholeDests(ctx, ks.game, speciesNo, turnNo)
}

// speciesRowID resolves a 1-based species number to its species.id row.
func speciesRowID(conn *sqlite.Conn, gameID int64, speciesNo int) (int64, bool, error) {
	var id int64
	found := false
	err := sqlitex.Execute(conn, `SELECT id FROM species WHERE game_id = ? AND species_no = ?`, &sqlitex.ExecOptions{
		Args: []any{gameID, speciesNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			found, id = true, stmt.ColumnInt64(0)
			return nil
		},
	})
	return id, found, err
}

// LatestSystemScan returns speciesNo's latest scan observation of (x, y, z)
// recorded with turn_no <= turnNo (ordered by turn_no DESC, seq DESC).
func (s *DB) LatestSystemScan(ctx context.Context, gameID int64, speciesNo, x, y, z, turnNo int) (model.SystemScan, bool, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return model.SystemScan{}, false, err
	}
	defer s.pool.Put(conn)

	spID, ok, err := speciesRowID(conn, gameID, speciesNo)
	if err != nil || !ok {
		return model.SystemScan{}, false, err
	}

	var sc model.SystemScan
	found := false
	err = sqlitex.Execute(conn, `SELECT turn_no, seq, num_planets, worm_here
		FROM knowledge_system_scan
		WHERE game_id = ? AND species_id = ? AND x = ? AND y = ? AND z = ? AND turn_no <= ?
		ORDER BY turn_no DESC, seq DESC
		LIMIT 1`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, x, y, z, turnNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			found = true
			sc = model.SystemScan{
				SpeciesID:  speciesNo,
				X:          x,
				Y:          y,
				Z:          z,
				Turn:       stmt.ColumnInt(0),
				Seq:        stmt.ColumnInt(1),
				NumPlanets: stmt.ColumnInt(2),
				WormHere:   stmt.ColumnInt(3) != 0,
			}
			return nil
		},
	})
	if err != nil || !found {
		return model.SystemScan{}, false, err
	}

	planetByOrbit := map[int]int{}
	err = sqlitex.Execute(conn, `SELECT orbit, diameter, gravity, temperature_class, pressure_class, mining_difficulty
		FROM knowledge_planet_scan
		WHERE game_id = ? AND species_id = ? AND x = ? AND y = ? AND z = ? AND turn_no = ? AND seq = ?
		ORDER BY orbit`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, x, y, z, sc.Turn, sc.Seq},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			orbit := stmt.ColumnInt(0)
			planetByOrbit[orbit] = len(sc.Planets)
			sc.Planets = append(sc.Planets, model.PlanetScan{
				Orbit:            orbit,
				Diameter:         stmt.ColumnInt(1),
				Gravity:          stmt.ColumnInt(2),
				TemperatureClass: stmt.ColumnInt(3),
				PressureClass:    stmt.ColumnInt(4),
				MiningDifficulty: stmt.ColumnInt(5),
			})
			return nil
		},
	})
	if err != nil {
		return model.SystemScan{}, false, err
	}

	err = sqlitex.Execute(conn, `SELECT orbit, slot, gas, percent
		FROM knowledge_planet_scan_gas
		WHERE game_id = ? AND species_id = ? AND x = ? AND y = ? AND z = ? AND turn_no = ? AND seq = ?
		ORDER BY orbit, slot`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, x, y, z, sc.Turn, sc.Seq},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			orbit, slot := stmt.ColumnInt(0), stmt.ColumnInt(1)
			pi, ok := planetByOrbit[orbit]
			if !ok || slot < 0 || slot >= 4 {
				return fmt.Errorf("planet scan gas orbit %d slot %d out of range", orbit, slot)
			}
			sc.Planets[pi].Gas[slot] = stmt.ColumnInt(2)
			sc.Planets[pi].GasPercent[slot] = stmt.ColumnInt(3)
			return nil
		},
	})
	if err != nil {
		return model.SystemScan{}, false, err
	}
	return sc, true, nil
}

// LatestSystemScans returns speciesNo's latest scan observation for every
// system it has scanned with turn_no <= turnNo, ordered by (x, y, z).
func (s *DB) LatestSystemScans(ctx context.Context, gameID int64, speciesNo, turnNo int) ([]model.SystemScan, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	spID, ok, err := speciesRowID(conn, gameID, speciesNo)
	if err != nil || !ok {
		return nil, err
	}

	var scans []model.SystemScan
	scanByCoord := map[[3]int]int{}
	err = sqlitex.Execute(conn, `WITH ranked AS (
		SELECT x, y, z, turn_no, seq, num_planets, worm_here,
		       ROW_NUMBER() OVER (PARTITION BY x, y, z ORDER BY turn_no DESC, seq DESC) AS rn
		FROM knowledge_system_scan
		WHERE game_id = ? AND species_id = ? AND turn_no <= ?
	)
	SELECT x, y, z, turn_no, seq, num_planets, worm_here
	FROM ranked
	WHERE rn = 1
	ORDER BY x, y, z`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, turnNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			x, y, z := stmt.ColumnInt(0), stmt.ColumnInt(1), stmt.ColumnInt(2)
			scanByCoord[[3]int{x, y, z}] = len(scans)
			scans = append(scans, model.SystemScan{
				SpeciesID:  speciesNo,
				X:          x,
				Y:          y,
				Z:          z,
				Turn:       stmt.ColumnInt(3),
				Seq:        stmt.ColumnInt(4),
				NumPlanets: stmt.ColumnInt(5),
				WormHere:   stmt.ColumnInt(6) != 0,
			})
			return nil
		},
	})
	if err != nil || len(scans) == 0 {
		return scans, err
	}

	planetByKey := map[[4]int][2]int{}
	err = sqlitex.Execute(conn, `WITH latest AS (
		SELECT x, y, z, turn_no, seq,
		       ROW_NUMBER() OVER (PARTITION BY x, y, z ORDER BY turn_no DESC, seq DESC) AS rn
		FROM knowledge_system_scan
		WHERE game_id = ? AND species_id = ? AND turn_no <= ?
	)
	SELECT p.x, p.y, p.z, p.orbit, p.diameter, p.gravity, p.temperature_class, p.pressure_class, p.mining_difficulty
	FROM knowledge_planet_scan p
	JOIN latest l ON l.rn = 1
		AND p.game_id = ? AND p.species_id = ?
		AND p.x = l.x AND p.y = l.y AND p.z = l.z
		AND p.turn_no = l.turn_no AND p.seq = l.seq
	ORDER BY p.x, p.y, p.z, p.orbit`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, turnNo, gameID, spID},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			x, y, z, orbit := stmt.ColumnInt(0), stmt.ColumnInt(1), stmt.ColumnInt(2), stmt.ColumnInt(3)
			si, ok := scanByCoord[[3]int{x, y, z}]
			if !ok {
				return fmt.Errorf("planet scan (%d,%d,%d) orbit %d has no system scan", x, y, z, orbit)
			}
			pi := len(scans[si].Planets)
			scans[si].Planets = append(scans[si].Planets, model.PlanetScan{
				Orbit:            orbit,
				Diameter:         stmt.ColumnInt(4),
				Gravity:          stmt.ColumnInt(5),
				TemperatureClass: stmt.ColumnInt(6),
				PressureClass:    stmt.ColumnInt(7),
				MiningDifficulty: stmt.ColumnInt(8),
			})
			planetByKey[[4]int{x, y, z, orbit}] = [2]int{si, pi}
			return nil
		},
	})
	if err != nil {
		return nil, err
	}

	err = sqlitex.Execute(conn, `WITH latest AS (
		SELECT x, y, z, turn_no, seq,
		       ROW_NUMBER() OVER (PARTITION BY x, y, z ORDER BY turn_no DESC, seq DESC) AS rn
		FROM knowledge_system_scan
		WHERE game_id = ? AND species_id = ? AND turn_no <= ?
	)
	SELECT g.x, g.y, g.z, g.orbit, g.slot, g.gas, g.percent
	FROM knowledge_planet_scan_gas g
	JOIN latest l ON l.rn = 1
		AND g.game_id = ? AND g.species_id = ?
		AND g.x = l.x AND g.y = l.y AND g.z = l.z
		AND g.turn_no = l.turn_no AND g.seq = l.seq
	ORDER BY g.x, g.y, g.z, g.orbit, g.slot`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, turnNo, gameID, spID},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			x, y, z, orbit, slot := stmt.ColumnInt(0), stmt.ColumnInt(1), stmt.ColumnInt(2), stmt.ColumnInt(3), stmt.ColumnInt(4)
			loc, ok := planetByKey[[4]int{x, y, z, orbit}]
			if !ok || slot < 0 || slot >= 4 {
				return fmt.Errorf("planet scan gas (%d,%d,%d) orbit %d slot %d out of range", x, y, z, orbit, slot)
			}
			pl := &scans[loc[0]].Planets[loc[1]]
			pl.Gas[slot] = stmt.ColumnInt(5)
			pl.GasPercent[slot] = stmt.ColumnInt(6)
			return nil
		},
	})
	if err != nil {
		return nil, err
	}
	return scans, nil
}

// LatestWormholeDests returns speciesNo's latest revealed wormhole destination
// for every system whose wormhole it has traversed with turn_no <= turnNo,
// ordered by (x, y, z).
func (s *DB) LatestWormholeDests(ctx context.Context, gameID int64, speciesNo, turnNo int) ([]model.WormholeDest, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	spID, ok, err := speciesRowID(conn, gameID, speciesNo)
	if err != nil || !ok {
		return nil, err
	}

	var out []model.WormholeDest
	err = sqlitex.Execute(conn, `WITH ranked AS (
		SELECT x, y, z, turn_no, seq, dest_x, dest_y, dest_z,
		       ROW_NUMBER() OVER (PARTITION BY x, y, z ORDER BY turn_no DESC, seq DESC) AS rn
		FROM knowledge_wormhole_dest
		WHERE game_id = ? AND species_id = ? AND turn_no <= ?
	)
	SELECT x, y, z, turn_no, seq, dest_x, dest_y, dest_z
	FROM ranked
	WHERE rn = 1
	ORDER BY x, y, z`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, turnNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			out = append(out, model.WormholeDest{
				SpeciesID: speciesNo,
				X:         stmt.ColumnInt(0),
				Y:         stmt.ColumnInt(1),
				Z:         stmt.ColumnInt(2),
				Turn:      stmt.ColumnInt(3),
				Seq:       stmt.ColumnInt(4),
				DestX:     stmt.ColumnInt(5),
				DestY:     stmt.ColumnInt(6),
				DestZ:     stmt.ColumnInt(7),
			})
			return nil
		},
	})
	return out, err
}
