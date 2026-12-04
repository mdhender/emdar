package main

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/config"
	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
	"github.com/peterbourgon/ff/v4"
)

func newSetupCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	setupFlags := ff.NewFlagSet("setup").SetParent(parent)
	gameRef := setupFlags.StringLong("game", "", "Game ID or name")
	seedFlag := setupFlags.Uint64Long("seed", 0, "Override RNG seed (default: game's seed)")

	// setup galaxy
	galFlags := ff.NewFlagSet("galaxy").SetParent(setupFlags)
	galSpecies := galFlags.IntLong("species", 0, "Number of species slots in the galaxy")
	galRadius := galFlags.IntLong("radius", 0, "Galaxy radius in parsecs (0 = suggested)")
	galStars := galFlags.IntLong("stars", 0, "Number of star systems (0 = suggested)")
	galCmd := &ff.Command{
		Name:      "galaxy",
		Usage:     "emdar setup galaxy --game ID_OR_NAME --species N [--radius R] [--stars S] [--seed N]",
		ShortHelp: "Generate the galaxy and star systems on turn 0",
		Flags:     galFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(galFlags, "game", "species"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			if !g.HasOpenTurn || g.OpenTurn != 0 {
				return fmt.Errorf("game %q is not in turn 0 setup", g.Name)
			}
			seed := g.Seed
			if f, ok := galFlags.GetFlag("seed"); ok && f.IsSet() {
				seed = *seedFlag
			}
			eng := engine.New(d.WorldStore(g.ID, 0), gameIDString(g)).WithSeed(seed)
			w, err := eng.CreateGalaxy(ctx, engine.GalaxyOptions{
				Species: *galSpecies,
				Radius:  *galRadius,
				Stars:   *galStars,
			})
			if err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s): generated galaxy (radius=%d, stars=%d, species_slots=%d)\n",
				g.ID, g.Name, w.Galaxy.Radius, len(w.Systems), w.Galaxy.DNumSpecies)
			return nil
		},
	}

	// setup templates
	tplFlags := ff.NewFlagSet("templates").SetParent(setupFlags)
	tplCmd := &ff.Command{
		Name:      "templates",
		Usage:     "emdar setup templates --game ID_OR_NAME [--seed N]",
		ShortHelp: "Generate home system templates on turn 0",
		Flags:     tplFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(tplFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			if !g.HasOpenTurn || g.OpenTurn != 0 {
				return fmt.Errorf("game %q is not in turn 0 setup", g.Name)
			}
			seed := g.Seed
			if f, ok := tplFlags.GetFlag("seed"); ok && f.IsSet() {
				seed = *seedFlag
			}
			eng := engine.New(d.WorldStore(g.ID, 0), gameIDString(g)).WithSeed(seed)
			if err := eng.CreateHomeSystemTemplates(ctx); err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s): generated home system templates\n", g.ID, g.Name)
			return nil
		},
	}

	// setup species
	spFlags := ff.NewFlagSet("species").SetParent(setupFlags)
	spConfig := spFlags.StringLong("config", "", "Path to species .cfg or .json file")
	spRadius := spFlags.IntLong("radius", 6, "Minimum distance between home systems in parsecs")
	spCmd := &ff.Command{
		Name:      "species",
		Usage:     "emdar setup species --game ID_OR_NAME --config FILE [--radius R] [--seed N]",
		ShortHelp: "Create species from a configuration file on turn 0",
		Flags:     spFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(spFlags, "game", "config"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			if !g.HasOpenTurn || g.OpenTurn != 0 {
				return fmt.Errorf("game %q is not in turn 0 setup", g.Name)
			}
			seed := g.Seed
			if f, ok := spFlags.GetFlag("seed"); ok && f.IsSet() {
				seed = *seedFlag
			}
			created, err := setupSpecies(ctx, d, g, *spConfig, *spRadius, seed)
			if err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s): created %d species\n", g.ID, g.Name, len(created))
			return nil
		},
	}

	// setup all
	allFlags := ff.NewFlagSet("all").SetParent(setupFlags)
	allConfig := allFlags.StringLong("config", "", "Path to species .cfg or .json file")
	allGalSpecies := allFlags.IntLong("species", 0, "Number of species slots in galaxy (default: count in config)")
	allGalRadius := allFlags.IntLong("galaxy-radius", 0, "Galaxy radius in parsecs (0 = suggested)")
	allStars := allFlags.IntLong("stars", 0, "Number of star systems (0 = suggested)")
	allSpRadius := allFlags.IntLong("species-radius", 6, "Minimum distance between home systems in parsecs")
	allRelease := allFlags.BoolLong("release", "Release turn 0 and open turn 1 after setup")
	allCmd := &ff.Command{
		Name:      "all",
		Usage:     "emdar setup all --game ID_OR_NAME --config FILE [--species N] [--galaxy-radius R] [--stars S] [--species-radius R] [--release]",
		ShortHelp: "Run full turn 0 setup (galaxy, templates, species, reports)",
		Flags:     allFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(allFlags, "game", "config"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			if !g.HasOpenTurn || g.OpenTurn != 0 {
				return fmt.Errorf("game %q is not in turn 0 setup", g.Name)
			}
			seed := g.Seed
			if f, ok := allFlags.GetFlag("seed"); ok && f.IsSet() {
				seed = *seedFlag
			}
			cfgs, err := config.ReadSpecies(*allConfig)
			if err != nil {
				return err
			}
			slots := *allGalSpecies
			if slots == 0 {
				slots = len(cfgs)
			}
			// Build turn 0 where a failure cannot touch the game, then save
			// it in one transaction (#1).
			staged, err := stageSetup(ctx, gameIDString(g), seed, engine.GalaxyOptions{
				Species: slots,
				Radius:  *allGalRadius,
				Stars:   *allStars,
			}, cfgs, *allSpRadius)
			if err != nil {
				return err
			}
			if err := d.SaveSetup(ctx, g.ID, staged); err != nil {
				return err
			}
			w, err := engine.New(d.WorldStore(g.ID, 0), gameIDString(g)).WithSeed(seed).LoadWorld(ctx)
			if err != nil {
				return err
			}
			for _, sp := range w.Species {
				rpt := engine.RenderReport(w, sp, engine.ReportOptions{})
				if err := d.SaveReport(ctx, g.ID, 0, sp.ID, rpt); err != nil {
					return err
				}
			}
			if *allRelease {
				if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
					return err
				}
				fmt.Printf("emdar: game %d (%s): setup complete (%d stars, %d species) and released turn 0 (turn 1 open)\n",
					g.ID, g.Name, len(w.Systems), len(w.Species))
				return nil
			}
			fmt.Printf("emdar: game %d (%s): setup complete (%d stars, %d species) on open turn 0\n",
				g.ID, g.Name, len(w.Systems), len(w.Species))
			return nil
		},
	}

	return &ff.Command{
		Name:        "setup",
		Usage:       "emdar setup <galaxy|templates|species|all> --game ID_OR_NAME ...",
		ShortHelp:   "Set up a game on turn 0",
		Flags:       setupFlags,
		Subcommands: []*ff.Command{galCmd, tplCmd, spCmd, allCmd},
	}
}

func setupSpecies(ctx context.Context, d *db.DB, g *db.Game, cfgPath string, radius int, seed uint64) ([]*config.SpeciesConfig, error) {
	cfgs, err := config.ReadSpecies(cfgPath)
	if err != nil {
		return nil, err
	}
	ws := d.WorldStore(g.ID, 0)
	w, err := ws.LoadWorld(ctx, gameIDString(g))
	if err != nil {
		return nil, err
	}
	start := len(w.Species)
	for i := range cfgs {
		if _, err := d.EnsureSpecies(ctx, g.ID, start+i+1); err != nil {
			return nil, err
		}
	}
	eng := engine.New(ws, gameIDString(g)).WithSeed(seed)
	if _, err := eng.CreateSpecies(ctx, cfgs, radius); err != nil {
		return nil, err
	}
	return cfgs, nil
}

// stageSetup runs the whole of turn 0's setup (galaxy, home system templates
// and species) in a private in-memory database and returns the resulting
// world. It runs the same engine steps, through the same store, as the
// setup galaxy, templates and species commands, so it makes the same world
// they would, but nothing reaches the game's database unless every step
// succeeds.
func stageSetup(ctx context.Context, gameID string, seed uint64, o engine.GalaxyOptions, cfgs []*config.SpeciesConfig, radius int) (*model.World, error) {
	m, err := db.OpenMemory("")
	if err != nil {
		return nil, err
	}
	defer m.Close()
	g, err := m.CreateGame(ctx, "setup", "", seed)
	if err != nil {
		return nil, err
	}
	for i := range cfgs {
		if _, err := m.EnsureSpecies(ctx, g.ID, i+1); err != nil {
			return nil, err
		}
	}
	eng := engine.New(m.WorldStore(g.ID, 0), gameID).WithSeed(seed)
	if _, err := eng.CreateGalaxy(ctx, o); err != nil {
		return nil, err
	}
	if err := eng.CreateHomeSystemTemplates(ctx); err != nil {
		return nil, err
	}
	if _, err := eng.CreateSpecies(ctx, cfgs, radius); err != nil {
		return nil, err
	}
	return eng.LoadWorld(ctx)
}
