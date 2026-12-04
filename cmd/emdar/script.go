package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"github.com/mdhender/emdar/internal/script"
	"github.com/peterbourgon/ff/v4"
)

func newScriptCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	fs := ff.NewFlagSet("script").SetParent(parent)
	gameRef := fs.StringLong("game", "", "Game ID or name")
	species := fs.IntLong("species", 0, "Run in this species' scope (default: gamemaster scope)")
	return &ff.Command{
		Name:      "script",
		Usage:     "emdar script --game ID_OR_NAME [--species N] FILE.star [-- ARG ...]",
		ShortHelp: "Run a read-only Starlark script against a game",
		LongHelp: "Runs FILE.star with the emdar module, which reads species, colonies, ships,\n" +
			"systems and scans as of any turn (as_of). Without --species the script sees\n" +
			"everything; with it, only that species' own data and the systems it has\n" +
			"scanned, as of released turns. ARGs are the script's emdar.args.\n" +
			"See docs/scripting.md.",
		Flags: fs,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(fs, "game"); err != nil {
				return err
			}
			if len(args) == 0 {
				return errors.New("give the script file to run")
			}
			if *species < 0 {
				return fmt.Errorf("--species %d: must be a species number", *species)
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			if *species > g.SpeciesCount {
				return fmt.Errorf("--species %d: game %q has %d species", *species, g.Name, g.SpeciesCount)
			}
			game := script.Game{
				ID: g.ID, Name: g.Name, Seed: g.Seed,
				OpenTurn: g.OpenTurn, HasOpenTurn: g.HasOpenTurn,
				ReleasedTurn: g.ReleasedTurn, HasReleasedTurn: g.HasReleasedTurn,
			}
			scriptArgs := args[1:]
			if len(scriptArgs) > 0 && scriptArgs[0] == "--" {
				scriptArgs = scriptArgs[1:]
			}
			// A species scope gets only the species' own view and its
			// knowledge events; only the gamemaster loads the world.
			var h *script.Host
			if *species != 0 {
				h = script.NewSpecies(game, d.KnowledgeStore(g.ID), *species)
			} else {
				load := func(ctx context.Context, turn int) (*model.World, error) {
					return d.WorldStore(g.ID, turn).LoadWorld(ctx, gameIDString(g))
				}
				h = script.NewGamemaster(game, load, d.KnowledgeStore(g.ID))
			}
			return h.Run(ctx, args[0], nil, scriptArgs)
		},
	}
}
