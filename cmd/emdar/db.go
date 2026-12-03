package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/mdhender/emdar/internal/db"
	"github.com/peterbourgon/ff/v4"
)

func newDBCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	dbFlags := ff.NewFlagSet("db").SetParent(parent)

	createFlags := ff.NewFlagSet("create").SetParent(dbFlags)
	createCmd := &ff.Command{
		Name:      "create",
		Usage:     "emdar db create [--db-path DIR]",
		ShortHelp: "Create a new multi-game temporal database",
		Flags:     createFlags,
		Exec: func(ctx context.Context, args []string) error {
			d, err := db.Create(*dbPath)
			if err != nil {
				return err
			}
			defer d.Close()
			ver, err := d.SchemaVersion(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("emdar: created %s (schema v%s)\n", filepath.Join(*dbPath, db.DatabaseName), ver)
			return nil
		},
	}

	infoFlags := ff.NewFlagSet("info").SetParent(dbFlags)
	infoCmd := &ff.Command{
		Name:      "info",
		Usage:     "emdar db info [--db-path DIR]",
		ShortHelp: "Show database schema version and game count",
		Flags:     infoFlags,
		Exec: func(ctx context.Context, args []string) error {
			d, err := db.Open(*dbPath)
			if err != nil {
				return err
			}
			defer d.Close()
			ver, err := d.SchemaVersion(ctx)
			if err != nil {
				return err
			}
			games, err := d.Games(ctx)
			if err != nil {
				return err
			}
			fmt.Printf("database: %s\nschema:   v%s\ngames:    %d\n",
				filepath.Join(*dbPath, db.DatabaseName), ver, len(games))
			return nil
		},
	}

	return &ff.Command{
		Name:        "db",
		Usage:       "emdar db <create|info>",
		ShortHelp:   "Manage the temporal SQLite database",
		Flags:       dbFlags,
		Subcommands: []*ff.Command{createCmd, infoCmd},
	}
}
