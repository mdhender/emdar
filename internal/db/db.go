// Package db implements emdar's multi-game temporal SQLite database.
//
// A persistent database is the file DatabaseName in a directory the caller
// names: Create makes it and Open opens it. The directory must already exist
// and be writable; nothing here creates a directory, and opening never creates
// a file, so a mistyped path cannot leave a database or folder behind. A
// transient database lives in memory (OpenMemory). Every open applies pending
// migrations.
package db

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/mdhender/emdar/internal/cerrs"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitemigration"
	"zombiezen.com/go/sqlite/sqlitex"
)

// DatabaseName is the file name of an emdar database in its directory.
const DatabaseName = "emdar.db"

// ApplicationID is the SQLite application_id that marks an emdar database:
// "EMDR" in ASCII.
const ApplicationID = 0x454D4452

// memoryName is what a shared in-memory database's name may contain.
var memoryName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// DB is an open multi-game temporal database. Every method takes a connection
// from the pool and puts it back before returning.
type DB struct {
	pool   *sqlitemigration.Pool
	memory bool
}

// databaseDir returns an error unless dir is an existing writable directory.
func databaseDir(dir string) error {
	if dir == "" {
		return errors.New("a database directory is required")
	}
	switch info, err := os.Stat(dir); {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("directory %s does not exist; emdar does not create directories", dir)
	case err != nil:
		return err
	case !info.IsDir():
		return fmt.Errorf("%s is not a directory", dir)
	}
	f, err := os.CreateTemp(dir, ".emdar-write-check-*")
	if err != nil {
		return fmt.Errorf("directory %s is not writable: %w", dir, err)
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// Create creates and initializes a new persistent emdar database (DatabaseName
// in dir). dir must exist and be writable, and must not already hold a
// database.
func Create(dir string) (*DB, error) {
	if err := databaseDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, DatabaseName)
	if _, err := os.Lstat(path); err == nil {
		return nil, fmt.Errorf("%s: %w", path, cerrs.ErrExists)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	pool, err := openPool(path, sqlite.OpenReadWrite|sqlite.OpenCreate|sqlite.OpenWAL)
	if err != nil {
		return nil, errors.Join(cerrs.ErrSchemaSetupFailed, err)
	}
	return &DB{pool: pool}, nil
}

// Open opens the emdar database in dir, which Create made, and applies pending
// migrations. dir must exist and be writable, since SQLite keeps its
// write-ahead log beside the database. It never creates a file.
func Open(dir string) (*DB, error) {
	if err := databaseDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, DatabaseName)
	switch info, err := os.Stat(path); {
	case errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("%s: %w; create it with emdar db create", path, cerrs.ErrNotExist)
	case err != nil:
		return nil, err
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("%s is not a file", path)
	}
	id, err := applicationID(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if id != ApplicationID {
		return nil, fmt.Errorf("%s is not an emdar database (application_id %#x, want %#x)", path, id, ApplicationID)
	}
	pool, err := openPool(path, sqlite.OpenReadWrite|sqlite.OpenWAL)
	if err != nil {
		return nil, errors.Join(cerrs.ErrSchemaUpgradeFailed, err)
	}
	return &DB{pool: pool}, nil
}

// OpenMemory opens a transient emdar database that lives only in memory. With
// an empty name it is a private database no other DB can reach, so tests can
// run in parallel.
func OpenMemory(name string) (*DB, error) {
	if name == "" {
		name = "private-" + rand.Text()
	} else if !memoryName.MatchString(name) {
		return nil, fmt.Errorf("in-memory database name %q: use letters, digits, '.', '_' and '-'", name)
	}
	uri := "file:emdar-memory-" + name + "?mode=memory&cache=shared"
	pool, err := openPool(uri, sqlite.OpenReadWrite|sqlite.OpenCreate|sqlite.OpenURI)
	if err != nil {
		return nil, errors.Join(cerrs.ErrSchemaSetupFailed, err)
	}
	return &DB{pool: pool, memory: true}, nil
}

// InMemory reports whether the database is transient.
func (s *DB) InMemory() bool {
	return s.memory
}

// SchemaVersion returns the number of migrations applied to the database.
func (s *DB) SchemaVersion(ctx context.Context) (string, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return "", err
	}
	defer s.pool.Put(conn)
	v, err := userVersion(conn)
	return strconv.Itoa(v), err
}

// Close closes the database.
func (s *DB) Close() error {
	return s.pool.Close()
}

// prepareConn refuses a database newer than this binary and applies the
// per-connection pragmas.
func prepareConn(conn *sqlite.Conn) error {
	version, err := userVersion(conn)
	if err != nil {
		return err
	}
	if version > len(schema.Migrations) {
		return fmt.Errorf("database schema version %d is newer than this emdar's %d: %w",
			version, len(schema.Migrations), cerrs.ErrSchemaTooNew)
	}
	for _, pragma := range []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
	} {
		if err := sqlitex.ExecuteTransient(conn, pragma, nil); err != nil {
			return err
		}
	}
	return nil
}

// userVersion returns the number of migrations applied to conn's database.
func userVersion(conn *sqlite.Conn) (int, error) {
	version := 0
	err := sqlitex.ExecuteTransient(conn, "PRAGMA user_version;", &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { version = stmt.ColumnInt(0); return nil },
	})
	return version, err
}

// openPool opens a migration-managed pool on uri and waits until every
// pending migration has been applied.
func openPool(uri string, flags sqlite.OpenFlags) (*sqlitemigration.Pool, error) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	pool := sqlitemigration.NewPool(uri, schema, sqlitemigration.Options{
		Flags:       flags,
		PrepareConn: prepareConn,
		OnError:     func(err error) { cancel(err) },
	})
	conn, err := pool.Take(ctx)
	if err != nil {
		pool.Close()
		if cause := context.Cause(ctx); cause != nil {
			return nil, cause
		}
		return nil, err
	}
	pool.Put(conn)
	return pool, nil
}

// applicationID reads the application_id of the database file at path without
// changing the file.
func applicationID(path string) (int32, error) {
	conn, err := sqlite.OpenConn(path, sqlite.OpenReadOnly)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var id int32
	err = sqlitex.ExecuteTransient(conn, "PRAGMA application_id;", &sqlitex.ExecOptions{
		ResultFunc: func(stmt *sqlite.Stmt) error { id = stmt.ColumnInt32(0); return nil },
	})
	return id, err
}
