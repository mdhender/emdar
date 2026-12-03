package main

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/peterbourgon/ff/v4"
)

func newViewCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	viewFlags := ff.NewFlagSet("view").SetParent(parent)
	gameRef := viewFlags.StringLong("game", "", "Game ID or name")
	turnFlag := viewFlags.IntLong("turn", 0, "Turn number (default: last released turn, else open turn)")

	// view list
	listFlags := ff.NewFlagSet("list").SetParent(viewFlags)
	planets := listFlags.BoolLong("planets", "Include planets in each star system")
	wormholes := listFlags.BoolLong("wormholes", "List natural wormholes only")
	listCmd := &ff.Command{
		Name:      "list",
		Usage:     "emdar view list --game ID_OR_NAME [--turn T] [--planets] [--wormholes]",
		ShortHelp: "List star systems in a game as of a turn",
		Flags:     listFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(listFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveReadTurn(listFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			w, err := d.WorldStore(g.ID, turnNo).LoadWorld(ctx, gameIDString(g))
			if err != nil {
				return err
			}
			fmt.Print(engine.ListGalaxy(w, *planets, *wormholes))
			return nil
		},
	}

	// view scan
	scanFlags := ff.NewFlagSet("scan").SetParent(viewFlags)
	x := scanFlags.IntLong("x", 0, "System X coordinate")
	y := scanFlags.IntLong("y", 0, "System Y coordinate")
	z := scanFlags.IntLong("z", 0, "System Z coordinate")
	scanCmd := &ff.Command{
		Name:      "scan",
		Usage:     "emdar view scan --game ID_OR_NAME --x X --y Y --z Z [--turn T]",
		ShortHelp: "Scan a star system as of a turn",
		Flags:     scanFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(scanFlags, "game", "x", "y", "z"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveReadTurn(scanFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			w, err := d.WorldStore(g.ID, turnNo).LoadWorld(ctx, gameIDString(g))
			if err != nil {
				return err
			}
			fmt.Print(engine.Scan(w, nil, *x, *y, *z))
			return nil
		},
	}

	// view stats
	statsFlags := ff.NewFlagSet("stats").SetParent(viewFlags)
	statsCmd := &ff.Command{
		Name:      "stats",
		Usage:     "emdar view stats --game ID_OR_NAME [--turn T]",
		ShortHelp: "Print species statistics as of a turn",
		Flags:     statsFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(statsFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveReadTurn(statsFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			w, err := d.WorldStore(g.ID, turnNo).LoadWorld(ctx, gameIDString(g))
			if err != nil {
				return err
			}
			fmt.Print(engine.Stats(w))
			return nil
		},
	}

	// view show
	showFlags := ff.NewFlagSet("show").SetParent(viewFlags)
	showCmd := &ff.Command{
		Name:      "show",
		Usage:     "emdar view show --game ID_OR_NAME [--turn T]",
		ShortHelp: "Print ASCII map of the galaxy as of a turn",
		Flags:     showFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(showFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveReadTurn(showFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			w, err := d.WorldStore(g.ID, turnNo).LoadWorld(ctx, gameIDString(g))
			if err != nil {
				return err
			}
			fmt.Print(engine.ShowGalaxyASCII(w))
			return nil
		},
	}

	return &ff.Command{
		Name:        "view",
		Usage:       "emdar view <list|scan|stats|show> --game ID_OR_NAME [--turn T]",
		ShortHelp:   "Inspect a game's state as of any turn",
		Flags:       viewFlags,
		Subcommands: []*ff.Command{listCmd, scanCmd, statsCmd, showCmd},
	}
}
