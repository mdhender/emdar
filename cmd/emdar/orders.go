package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/peterbourgon/ff/v4"
)

func newOrdersCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	ordersFlags := ff.NewFlagSet("orders").SetParent(parent)
	gameRef := ordersFlags.StringLong("game", "", "Game ID or name")
	turnFlag := ordersFlags.IntLong("turn", 0, "Turn number (default: open turn)")

	// orders submit
	subFlags := ff.NewFlagSet("submit").SetParent(ordersFlags)
	subSpecies := subFlags.IntLong("species", 0, "1-based species number")
	subFile := subFlags.StringLong("file", "", "Order file path")
	subCmd := &ff.Command{
		Name:      "submit",
		Usage:     "emdar orders submit --game ID_OR_NAME --species N --file FILE [--turn T]",
		ShortHelp: "Submit an order file for one species",
		Flags:     subFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(subFlags, "game", "species", "file"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveOpenTurn(subFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			body, err := os.ReadFile(*subFile)
			if err != nil {
				return err
			}
			rev, err := d.SubmitOrders(ctx, g.ID, turnNo, *subSpecies, body)
			if err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s) turn %d: submitted orders for species %d (rev %d, %d bytes)\n",
				g.ID, g.Name, turnNo, *subSpecies, rev, len(body))
			return nil
		},
	}

	// orders submit-dir
	dirFlags := ff.NewFlagSet("submit-dir").SetParent(ordersFlags)
	dirPath := dirFlags.StringLong("dir", "", "Directory containing spNN.ord files")
	dirCmd := &ff.Command{
		Name:      "submit-dir",
		Usage:     "emdar orders submit-dir --game ID_OR_NAME --dir DIR [--turn T]",
		ShortHelp: "Submit all spNN.ord files in a directory for the open turn",
		Flags:     dirFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(dirFlags, "game", "dir"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveOpenTurn(dirFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			species, err := d.Species(ctx, g.ID)
			if err != nil {
				return err
			}
			count := 0
			for _, sp := range species {
				p := filepath.Join(*dirPath, fmt.Sprintf("sp%02d.ord", sp.SpeciesNo))
				body, err := os.ReadFile(p)
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					return err
				}
				if _, err := d.SubmitOrders(ctx, g.ID, turnNo, sp.SpeciesNo, body); err != nil {
					return err
				}
				count++
			}
			fmt.Printf("emdar: game %d (%s) turn %d: submitted %d order files from %s\n",
				g.ID, g.Name, turnNo, count, *dirPath)
			return nil
		},
	}

	// orders generate
	genFlags := ff.NewFlagSet("generate").SetParent(ordersFlags)
	genOut := genFlags.StringLong("out", "", "Optional directory to write spNN.ord files")
	genSubmit := genFlags.BoolLong("submit", "Submit generated default orders into the database")
	genCmd := &ff.Command{
		Name:      "generate",
		Usage:     "emdar orders generate --game ID_OR_NAME [--out DIR] [--submit] [--turn T]",
		ShortHelp: "Generate default orders for all species",
		Flags:     genFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(genFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveOpenTurn(genFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			ws := d.WorldStore(g.ID, turnNo)
			eng := engine.New(ws, gameIDString(g)).WithSeed(g.Seed)
			ords, err := eng.CreateOrders(ctx, nil, func(int) bool { return true })
			if err != nil {
				return err
			}
			var ids []int
			for id := range ords {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			for _, id := range ids {
				if *genOut != "" {
					if err := os.MkdirAll(*genOut, 0o755); err != nil {
						return err
					}
					p := filepath.Join(*genOut, fmt.Sprintf("sp%02d.ord", id))
					if err := os.WriteFile(p, ords[id], 0o644); err != nil {
						return err
					}
				}
				if *genSubmit {
					if _, err := d.SubmitOrders(ctx, g.ID, turnNo, id, ords[id]); err != nil {
						return err
					}
				}
			}
			fmt.Printf("emdar: game %d (%s) turn %d: generated default orders for %d species\n",
				g.ID, g.Name, turnNo, len(ids))
			return nil
		},
	}

	// orders list
	listFlags := ff.NewFlagSet("list").SetParent(ordersFlags)
	listCmd := &ff.Command{
		Name:      "list",
		Usage:     "emdar orders list --game ID_OR_NAME [--turn T]",
		ShortHelp: "List submitted orders for a turn",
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
			turnNo := g.OpenTurn
			if f, ok := listFlags.GetFlag("turn"); ok && f.IsSet() {
				turnNo = *turnFlag
			}
			ords, err := d.LatestOrders(ctx, g.ID, turnNo)
			if err != nil {
				return err
			}
			species, err := d.Species(ctx, g.ID)
			if err != nil {
				return err
			}
			for _, sp := range species {
				if b, ok := ords[sp.SpeciesNo]; ok {
					fmt.Printf("species %2d: submitted (%d bytes)\n", sp.SpeciesNo, len(b))
				} else {
					fmt.Printf("species %2d: none\n", sp.SpeciesNo)
				}
			}
			return nil
		},
	}

	return &ff.Command{
		Name:        "orders",
		Usage:       "emdar orders <submit|submit-dir|generate|list> --game ID_OR_NAME ...",
		ShortHelp:   "Manage player orders for a game's turn",
		Flags:       ordersFlags,
		Subcommands: []*ff.Command{subCmd, dirCmd, genCmd, listCmd},
	}
}
