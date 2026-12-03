package main

import (
	"context"
	"fmt"

	"github.com/peterbourgon/ff/v4"
)

func newTurnCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	turnFlags := ff.NewFlagSet("turn").SetParent(parent)
	gameRef := turnFlags.StringLong("game", "", "Game ID or name")
	turnFlag := turnFlags.IntLong("turn", 0, "Turn number (default: open turn)")

	releaseFlags := ff.NewFlagSet("release").SetParent(turnFlags)
	releaseCmd := &ff.Command{
		Name:      "release",
		Usage:     "emdar turn release --game ID_OR_NAME [--turn T]",
		ShortHelp: "Release the open turn and open the next turn",
		Flags:     releaseFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(releaseFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveOpenTurn(releaseFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			if err := d.ReleaseTurn(ctx, g.ID, turnNo); err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s): released turn %d (turn %d is now open)\n",
				g.ID, g.Name, turnNo, turnNo+1)
			return nil
		},
	}

	discardFlags := ff.NewFlagSet("discard").SetParent(turnFlags)
	discardCmd := &ff.Command{
		Name:      "discard",
		Usage:     "emdar turn discard --game ID_OR_NAME [--turn T]",
		ShortHelp: "Discard the open turn's candidate world rows",
		Flags:     discardFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(discardFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveOpenTurn(discardFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			if err := d.DiscardTurn(ctx, g.ID, turnNo); err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s): discarded candidate state for turn %d\n",
				g.ID, g.Name, turnNo)
			return nil
		},
	}

	listFlags := ff.NewFlagSet("list").SetParent(turnFlags)
	listCmd := &ff.Command{
		Name:      "list",
		Usage:     "emdar turn list --game ID_OR_NAME",
		ShortHelp: "List all turns for a game",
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
			turns, err := d.Turns(ctx, g.ID)
			if err != nil {
				return err
			}
			for _, t := range turns {
				if t.Released {
					fmt.Printf("turn %d: released (%s)\n", t.TurnNo, t.ReleasedAt.Format("2006-01-02T15:04:05Z"))
				} else {
					fmt.Printf("turn %d: open\n", t.TurnNo)
				}
			}
			return nil
		},
	}

	return &ff.Command{
		Name:        "turn",
		Usage:       "emdar turn <release|discard|list> --game ID_OR_NAME ...",
		ShortHelp:   "Manage turn lifecycle (release, discard, list)",
		Flags:       turnFlags,
		Subcommands: []*ff.Command{releaseCmd, discardCmd, listCmd},
	}
}
