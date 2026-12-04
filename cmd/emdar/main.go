// Package main implements the emdar multi-game Far Horizons CLI.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/maloquacious/dotenv"
	"github.com/mdhender/emdar"
	"github.com/mdhender/emdar/internal/db"
	"github.com/peterbourgon/ff/v4"
	"github.com/peterbourgon/ff/v4/ffhelp"
)

func main() {
	rootFlags := ff.NewFlagSet("emdar")
	dbPath := rootFlags.StringLong("db-path", ".", "Directory containing emdar.db")

	rootCmd := &ff.Command{
		Name:      "emdar",
		Usage:     "emdar [--db-path DIR] <subcommand> [flags]",
		ShortHelp: "Multi-game Far Horizons engine CLI",
		LongHelp:  "emdar runs multiple Far Horizons games against a single temporal SQLite database.",
		Flags:     rootFlags,
		Subcommands: []*ff.Command{
			newDBCmd(rootFlags, dbPath),
			newGameCmd(rootFlags, dbPath),
			newSetupCmd(rootFlags, dbPath),
			newOrdersCmd(rootFlags, dbPath),
			newRunCmd(rootFlags, dbPath),
			newTurnCmd(rootFlags, dbPath),
			newCorrectCmd(rootFlags, dbPath),
			newReportCmd(rootFlags, dbPath),
			newViewCmd(rootFlags, dbPath),
			newScriptCmd(rootFlags, dbPath),
			newVersionCmd(rootFlags),
		},
	}

	if err := execute(context.Background(), rootCmd, os.Args[1:]); err != nil {
		if errors.Is(err, ff.ErrHelp) || errors.Is(err, ff.ErrNoExec) {
			fmt.Fprintf(os.Stderr, "%s\n", ffhelp.Command(rootCmd))
			os.Exit(0)
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func execute(ctx context.Context, cmd *ff.Command, args []string) error {
	env := os.Getenv("EMDAR_ENV")
	if env == "" {
		env = "development"
	}
	if err := dotenv.Load(env); err != nil && !errors.Is(err, dotenv.ErrClosedDirectory) {
		return fmt.Errorf("EMDAR_ENV %s: %w", env, err)
	}
	return cmd.ParseAndRun(ctx, args, ff.WithEnvVarPrefix("EMDAR"))
}

func newVersionCmd(parent *ff.FlagSet) *ff.Command {
	fs := ff.NewFlagSet("version").SetParent(parent)
	return &ff.Command{
		Name:      "version",
		Usage:     "emdar version",
		ShortHelp: "Print emdar version",
		Flags:     fs,
		Exec: func(ctx context.Context, args []string) error {
			fmt.Println(emdar.Version())
			return nil
		},
	}
}

func requireFlags(fs *ff.FlagSet, names ...string) error {
	for _, name := range names {
		f, ok := fs.GetFlag(name)
		if !ok || !f.IsSet() {
			return fmt.Errorf("--%s is required", name)
		}
	}
	return nil
}

func openDBAndGame(ctx context.Context, dbPath, gameRef string) (*db.DB, *db.Game, error) {
	d, err := db.Open(dbPath)
	if err != nil {
		return nil, nil, err
	}
	g, err := d.ResolveGame(ctx, gameRef)
	if err != nil {
		_ = d.Close()
		return nil, nil, err
	}
	return d, g, nil
}

// resolveReadTurn picks the turn to read: explicit --turn if set, otherwise
// the last released turn if one exists, otherwise the open turn.
func resolveReadTurn(fs *ff.FlagSet, turnFlag int, g *db.Game) (int, error) {
	if f, ok := fs.GetFlag("turn"); ok && f.IsSet() {
		return turnFlag, nil
	}
	if g.HasReleasedTurn {
		return g.ReleasedTurn, nil
	}
	if g.HasOpenTurn {
		return g.OpenTurn, nil
	}
	return 0, fmt.Errorf("game %q has no turns", g.Name)
}

// resolveOpenTurn returns the game's open turn, verifying an explicit --turn
// flag matches it if provided.
func resolveOpenTurn(fs *ff.FlagSet, turnFlag int, g *db.Game) (int, error) {
	if !g.HasOpenTurn {
		return 0, fmt.Errorf("game %q has no open turn", g.Name)
	}
	if f, ok := fs.GetFlag("turn"); ok && f.IsSet() && turnFlag != g.OpenTurn {
		return 0, fmt.Errorf("turn %d is not the open turn of game %q (open turn is %d)", turnFlag, g.Name, g.OpenTurn)
	}
	return g.OpenTurn, nil
}

func gameIDString(g *db.Game) string {
	return strconv.FormatInt(g.ID, 10)
}
