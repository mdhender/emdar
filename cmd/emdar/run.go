package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mdhender/emdar"
	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
	"github.com/peterbourgon/ff/v4"
)

func newRunCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	runFlags := ff.NewFlagSet("run").SetParent(parent)
	gameRef := runFlags.StringLong("game", "", "Game ID or name")
	ordersDir := runFlags.StringLong("orders", "", "Optional directory holding spNN.ord files (default: use stored orders)")
	seedFlag := runFlags.Uint64Long("seed", 0, "Override RNG seed (default: game's seed)")

	// run turn
	turnFlags := ff.NewFlagSet("turn").SetParent(runFlags)
	defaultOrders := turnFlags.BoolLong("default-orders", "Generate default orders for species with no submitted orders")
	release := turnFlags.BoolLong("release", "Release the turn and open the next turn after processing")
	turnCmd := &ff.Command{
		Name:      "turn",
		Usage:     "emdar run turn --game ID_OR_NAME [--orders DIR] [--default-orders] [--seed N] [--release]",
		ShortHelp: "Run all phases of the open turn and generate reports",
		Flags:     turnFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(turnFlags, "game"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			if !g.HasOpenTurn {
				return fmt.Errorf("game %q has no open turn", g.Name)
			}
			if g.OpenTurn == 0 {
				return fmt.Errorf("game %q is still on turn 0; release turn 0 before running turns", g.Name)
			}
			seed := g.Seed
			if f, ok := turnFlags.GetFlag("seed"); ok && f.IsSet() {
				seed = *seedFlag
			}
			return runFullTurn(ctx, d, g, g.OpenTurn, *ordersDir, seed, *defaultOrders, *release)
		},
	}

	phaseCmd := func(name, help string, fs *ff.FlagSet, phase func() string) *ff.Command {
		if fs == nil {
			fs = ff.NewFlagSet(name).SetParent(runFlags)
		}
		return &ff.Command{
			Name:      name,
			Usage:     fmt.Sprintf("emdar run %s --game ID_OR_NAME [--orders DIR] [--seed N]", name),
			ShortHelp: help,
			Flags:     fs,
			Exec: func(ctx context.Context, args []string) error {
				if err := requireFlags(fs, "game"); err != nil {
					return err
				}
				d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
				if err != nil {
					return err
				}
				defer d.Close()
				if !g.HasOpenTurn {
					return fmt.Errorf("game %q has no open turn", g.Name)
				}
				seed := g.Seed
				if f, ok := fs.GetFlag("seed"); ok && f.IsSet() {
					seed = *seedFlag
				}
				return runSinglePhase(ctx, d, g, g.OpenTurn, *ordersDir, seed, phase())
			},
		}
	}
	fixed := func(phase string) func() string { return func() string { return phase } }

	combatFlags := ff.NewFlagSet("combat").SetParent(runFlags)
	strike := combatFlags.BoolLong("strike", "Run strike combat instead of normal combat")
	combatPhase := func() string {
		if *strike {
			return engine.PhaseStrike
		}
		return engine.PhaseCombat
	}

	return &ff.Command{
		Name:      "run",
		Usage:     "emdar run <turn|phase> --game ID_OR_NAME ...",
		ShortHelp: "Run a complete turn or an individual phase",
		Flags:     runFlags,
		Subcommands: []*ff.Command{
			turnCmd,
			phaseCmd("locations", "Rebuild the locations index", nil, fixed(engine.PhaseLocations)),
			phaseCmd("combat", "Run combat phase (or strike with --strike)", combatFlags, combatPhase),
			phaseCmd("pre-departure", "Run pre-departure phase", nil, fixed(engine.PhasePreDeparture)),
			phaseCmd("jump", "Run jump phase", nil, fixed(engine.PhaseJump)),
			phaseCmd("production", "Run production phase", nil, fixed(engine.PhaseProduction)),
			phaseCmd("post-arrival", "Run post-arrival phase", nil, fixed(engine.PhasePostArrival)),
			phaseCmd("strike-locations", "Rebuild locations index before strikes", nil, fixed(engine.PhaseStrikeLocs)),
			phaseCmd("strike", "Run strike combat phase", nil, fixed(engine.PhaseStrike)),
			phaseCmd("finish", "Run finish phase", nil, fixed(engine.PhaseFinish)),
		},
	}
}

func runFullTurn(ctx context.Context, d *db.DB, g *db.Game, turnNo int, ordersDir string, seed uint64, useDefaults, release bool) error {
	// Discard any previous uncommitted candidate state so reruns start cleanly
	// from the last released turn.
	if err := d.DiscardTurn(ctx, g.ID, turnNo); err != nil {
		return fmt.Errorf("reset open turn: %w", err)
	}

	ws := d.WorldStore(g.ID, turnNo)
	eng := engine.New(ws, gameIDString(g)).WithSeed(seed)

	w, err := eng.LoadWorld(ctx)
	if err != nil {
		return fmt.Errorf("load world: %w", err)
	}

	// Apply the gamemaster's corrections before anything reads the world, so
	// default orders and every phase see them. The discard above left them in
	// turn_correction, so each rerun applies them again.
	corrections, err := d.Corrections(ctx, g.ID, turnNo, true)
	if err != nil {
		return err
	}
	var corrected []string
	if len(corrections) > 0 {
		if corrected, err = applyCorrections(w, corrections); err != nil {
			return err
		}
		if err := eng.IngestWorld(ctx, w); err != nil {
			return fmt.Errorf("save corrections: %w", err)
		}
	}

	ords, err := loadTurnOrders(ctx, d, g.ID, turnNo, ordersDir, w, useDefaults)
	if err != nil {
		return err
	}

	runNo, err := d.StartTurnRun(ctx, g.ID, turnNo, seed, emdar.Version().String())
	if err != nil {
		return fmt.Errorf("start turn run: %w", err)
	}

	seq := 0
	if len(corrections) > 0 {
		seq++
		out := []byte(strings.Join(corrected, "\n") + "\n")
		if err := d.RecordTurnRunStep(ctx, g.ID, turnNo, runNo, seq, "corrections", out, ""); err != nil {
			_ = d.FinishTurnRun(ctx, g.ID, turnNo, runNo, true)
			return err
		}
		fmt.Printf("emdar: game %d (%s) turn %d: applied %d corrections\n", g.ID, g.Name, turnNo, len(corrections))
	}
	for _, phase := range engine.PhaseNames() {
		seq++
		if err := eng.RunPhase(ctx, phase, ords); err != nil {
			_ = d.RecordTurnRunStep(ctx, g.ID, turnNo, runNo, seq, phase, nil, err.Error())
			_ = d.FinishTurnRun(ctx, g.ID, turnNo, runNo, true)
			return fmt.Errorf("phase %s: %w", phase, err)
		}
		if err := d.RecordTurnRunStep(ctx, g.ID, turnNo, runNo, seq, phase, nil, ""); err != nil {
			_ = d.FinishTurnRun(ctx, g.ID, turnNo, runNo, true)
			return err
		}
	}

	// Render and store reports for every species.
	seq++
	w, err = eng.LoadWorld(ctx)
	if err != nil {
		_ = d.RecordTurnRunStep(ctx, g.ID, turnNo, runNo, seq, "reports", nil, err.Error())
		_ = d.FinishTurnRun(ctx, g.ID, turnNo, runNo, true)
		return fmt.Errorf("load world for reports: %w", err)
	}
	for _, sp := range w.Species {
		rpt := engine.RenderReport(w, sp, engine.ReportOptions{})
		if err := d.SaveReport(ctx, g.ID, turnNo, sp.ID, rpt); err != nil {
			_ = d.RecordTurnRunStep(ctx, g.ID, turnNo, runNo, seq, "reports", nil, err.Error())
			_ = d.FinishTurnRun(ctx, g.ID, turnNo, runNo, true)
			return err
		}
	}
	if err := d.RecordTurnRunStep(ctx, g.ID, turnNo, runNo, seq, "reports", nil, ""); err != nil {
		_ = d.FinishTurnRun(ctx, g.ID, turnNo, runNo, true)
		return err
	}
	if err := d.FinishTurnRun(ctx, g.ID, turnNo, runNo, false); err != nil {
		return err
	}

	if release {
		if err := d.ReleaseTurn(ctx, g.ID, turnNo); err != nil {
			return err
		}
		fmt.Printf("emdar: game %d (%s): ran and released turn %d (run %d, turn %d is now open)\n",
			g.ID, g.Name, turnNo, runNo, turnNo+1)
		return nil
	}
	fmt.Printf("emdar: game %d (%s): ran turn %d (run %d, candidate ready to review/release)\n",
		g.ID, g.Name, turnNo, runNo)
	return nil
}

func runSinglePhase(ctx context.Context, d *db.DB, g *db.Game, turnNo int, ordersDir string, seed uint64, phase string) error {
	ws := d.WorldStore(g.ID, turnNo)
	eng := engine.New(ws, gameIDString(g)).WithSeed(seed)
	w, err := eng.LoadWorld(ctx)
	if err != nil {
		return fmt.Errorf("load world: %w", err)
	}
	ords, err := loadTurnOrders(ctx, d, g.ID, turnNo, ordersDir, w, false)
	if err != nil {
		return err
	}
	if err := eng.RunPhase(ctx, phase, ords); err != nil {
		return err
	}
	fmt.Printf("emdar: game %d (%s) turn %d: ran phase %s\n", g.ID, g.Name, turnNo, phase)
	return nil
}

func loadTurnOrders(ctx context.Context, d *db.DB, gameID int64, turnNo int, ordersDir string, w *model.World, useDefaults bool) (engine.Orders, error) {
	var ords engine.Orders
	if ordersDir != "" {
		ords = engine.Orders{}
		for _, sp := range w.Species {
			b, err := os.ReadFile(filepath.Join(ordersDir, fmt.Sprintf("sp%02d.ord", sp.ID)))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("read orders: %w", err)
			}
			ords[sp.ID] = b
		}
	} else {
		stored, err := d.LatestOrders(ctx, gameID, turnNo)
		if err != nil {
			return nil, err
		}
		ords = engine.Orders(stored)
	}
	if useDefaults {
		for _, sp := range w.Species {
			if _, ok := ords[sp.ID]; !ok {
				ords[sp.ID] = engine.DefaultOrders(w, sp)
			}
		}
	}
	return ords, nil
}
