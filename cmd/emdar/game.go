package main

import (
	"context"
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/mdhender/emdar/internal/db"
	"github.com/peterbourgon/ff/v4"
)

func newGameCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	gameFlags := ff.NewFlagSet("game").SetParent(parent)

	createFlags := ff.NewFlagSet("create").SetParent(gameFlags)
	name := createFlags.StringLong("name", "", "Unique game name")
	desc := createFlags.StringLong("description", "", "Optional game description")
	seed := createFlags.Uint64Long("seed", 0, "RNG seed (0 generates a random seed)")
	createCmd := &ff.Command{
		Name:      "create",
		Usage:     "emdar game create --name NAME [--description TEXT] [--seed N]",
		ShortHelp: "Create a new game in the database",
		Flags:     createFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(createFlags, "name"); err != nil {
				return err
			}
			d, err := db.Open(*dbPath)
			if err != nil {
				return err
			}
			defer d.Close()
			g, err := d.CreateGame(ctx, *name, *desc, *seed)
			if err != nil {
				return err
			}
			fmt.Printf("emdar: created game %d (%s) state=%s seed=%d open_turn=%d\n",
				g.ID, g.Name, g.State, g.Seed, g.OpenTurn)
			return nil
		},
	}

	listFlags := ff.NewFlagSet("list").SetParent(gameFlags)
	listCmd := &ff.Command{
		Name:      "list",
		Usage:     "emdar game list",
		ShortHelp: "List all active games",
		Flags:     listFlags,
		Exec: func(ctx context.Context, args []string) error {
			d, err := db.Open(*dbPath)
			if err != nil {
				return err
			}
			defer d.Close()
			games, err := d.Games(ctx)
			if err != nil {
				return err
			}
			if len(games) == 0 {
				fmt.Println("No active games.")
				return nil
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tSTATE\tOPEN\tRELEASED\tSPECIES\tGALAXY\tSEED")
			for _, g := range games {
				openStr := "-"
				if g.HasOpenTurn {
					openStr = fmt.Sprintf("%d", g.OpenTurn)
				}
				relStr := "-"
				if g.HasReleasedTurn {
					relStr = fmt.Sprintf("%d", g.ReleasedTurn)
				}
				galStr := "no"
				if g.HasGalaxy {
					galStr = "yes"
				}
				fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%d\t%s\t%d\n",
					g.ID, g.Name, g.State, openStr, relStr, g.SpeciesCount, galStr, g.Seed)
			}
			return tw.Flush()
		},
	}

	showFlags := ff.NewFlagSet("show").SetParent(gameFlags)
	showGame := showFlags.StringLong("game", "", "Game ID or name")
	showCmd := &ff.Command{
		Name:      "show",
		Usage:     "emdar game show --game ID_OR_NAME",
		ShortHelp: "Show details and turns for a game",
		Flags:     showFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(showFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *showGame)
			if err != nil {
				return err
			}
			defer d.Close()
			turns, err := d.Turns(ctx, g.ID)
			if err != nil {
				return err
			}
			fmt.Printf("ID:          %d\nName:        %s\nState:       %s\nSeed:        %d\nGalaxy:      %t\nSpecies:     %d\nCreated:     %s\n",
				g.ID, g.Name, g.State, g.Seed, g.HasGalaxy, g.SpeciesCount, g.CreatedAt.Format("2006-01-02T15:04:05Z"))
			if g.Description != "" {
				fmt.Printf("Description: %s\n", g.Description)
			}
			fmt.Println("Turns:")
			for _, t := range turns {
				if t.Released {
					fmt.Printf("  turn %d: released (%s)\n", t.TurnNo, t.ReleasedAt.Format("2006-01-02T15:04:05Z"))
				} else {
					fmt.Printf("  turn %d: open\n", t.TurnNo)
				}
			}
			return nil
		},
	}

	delFlags := ff.NewFlagSet("delete").SetParent(gameFlags)
	delGame := delFlags.StringLong("game", "", "Game ID or name")
	remove := delFlags.BoolLong("remove", "Permanently remove all rows after soft-deleting")
	delCmd := &ff.Command{
		Name:      "delete",
		Usage:     "emdar game delete --game ID_OR_NAME [--remove]",
		ShortHelp: "Delete a game",
		Flags:     delFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(delFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *delGame)
			if err != nil {
				return err
			}
			defer d.Close()
			if err := d.DeleteGame(ctx, g.ID); err != nil {
				return err
			}
			if *remove {
				if err := d.RemoveGame(ctx, g.ID); err != nil {
					return err
				}
				fmt.Printf("emdar: removed game %d (%s)\n", g.ID, g.Name)
				return nil
			}
			fmt.Printf("emdar: deleted game %d (%s)\n", g.ID, g.Name)
			return nil
		},
	}

	return &ff.Command{
		Name:        "game",
		Usage:       "emdar game <create|list|show|delete>",
		ShortHelp:   "Manage games in the database",
		Flags:       gameFlags,
		Subcommands: []*ff.Command{createCmd, listCmd, showCmd, delCmd},
	}
}
