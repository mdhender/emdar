package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mdhender/emdar/internal/cerrs"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/peterbourgon/ff/v4"
)

func newReportCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	rptFlags := ff.NewFlagSet("report").SetParent(parent)
	gameRef := rptFlags.StringLong("game", "", "Game ID or name")
	turnFlag := rptFlags.IntLong("turn", 0, "Turn number (default: last released turn, else open turn)")

	// report show
	showFlags := ff.NewFlagSet("show").SetParent(rptFlags)
	showSpecies := showFlags.IntLong("species", 0, "1-based species number")
	showRender := showFlags.BoolLong("render", "Render live from the world instead of reading stored report")
	showCmd := &ff.Command{
		Name:      "show",
		Usage:     "emdar report show --game ID_OR_NAME --species N [--turn T] [--render]",
		ShortHelp: "Print a species' turn report",
		Flags:     showFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(showFlags, "game", "species"); err != nil {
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
			if !*showRender {
				body, err := d.Report(ctx, g.ID, turnNo, *showSpecies)
				if err == nil {
					_, err = os.Stdout.Write(body)
					return err
				}
				if !errors.Is(err, cerrs.ErrNotExist) {
					return err
				}
			}
			eng := engine.New(d.WorldStore(g.ID, turnNo), gameIDString(g))
			body, err := eng.RenderReport(ctx, *showSpecies, engine.ReportOptions{})
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(body)
			return err
		},
	}

	// report write
	writeFlags := ff.NewFlagSet("write").SetParent(rptFlags)
	writeOut := writeFlags.StringLong("out", "", "Output directory for spNN.rpt.tT files")
	writeCmd := &ff.Command{
		Name:      "write",
		Usage:     "emdar report write --game ID_OR_NAME --out DIR [--turn T]",
		ShortHelp: "Write turn reports for all species to a directory",
		Flags:     writeFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(writeFlags, "game", "out"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveReadTurn(writeFlags, *turnFlag, g)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(*writeOut, 0o755); err != nil {
				return err
			}
			eng := engine.New(d.WorldStore(g.ID, turnNo), gameIDString(g))
			w, err := eng.LoadWorld(ctx)
			if err != nil {
				return err
			}
			for _, sp := range w.Species {
				body, err := d.Report(ctx, g.ID, turnNo, sp.ID)
				if errors.Is(err, cerrs.ErrNotExist) {
					body = engine.RenderReport(w, sp, engine.ReportOptions{})
				} else if err != nil {
					return err
				}
				p := filepath.Join(*writeOut, fmt.Sprintf("sp%02d.rpt.t%d", sp.ID, turnNo))
				if err := os.WriteFile(p, body, 0o644); err != nil {
					return err
				}
			}
			fmt.Printf("emdar: game %d (%s) turn %d: wrote %d reports to %s\n",
				g.ID, g.Name, turnNo, len(w.Species), *writeOut)
			return nil
		},
	}

	return &ff.Command{
		Name:        "report",
		Usage:       "emdar report <show|write> --game ID_OR_NAME ...",
		ShortHelp:   "Read or export turn reports",
		Flags:       rptFlags,
		Subcommands: []*ff.Command{showCmd, writeCmd},
	}
}
