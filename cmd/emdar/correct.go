package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
	"github.com/peterbourgon/ff/v4"
)

func newCorrectCmd(parent *ff.FlagSet, dbPath *string) *ff.Command {
	correctFlags := ff.NewFlagSet("correct").SetParent(parent)
	gameRef := correctFlags.StringLong("game", "", "Game ID or name")

	// correct species
	spFlags := ff.NewFlagSet("species").SetParent(correctFlags)
	spSpecies := spFlags.IntLong("species", 0, "1-based species number")
	spCmd := &ff.Command{
		Name:      "species",
		Usage:     "emdar correct species --game ID_OR_NAME --species N FIELD VALUE [FIELD VALUE ...]",
		ShortHelp: "Correct a species for the open turn (mi ma ml gv ls bi eu hp govt-type)",
		LongHelp: "Stores corrections that every run of the open turn applies before its first phase.\n" +
			"FIELD is a tech level (mi ma ml gv ls bi), banked economic units (eu), the home\n" +
			"planet's original economic base (hp), or the government type (govt-type).",
		Flags: spFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(spFlags, "game", "species"); err != nil {
				return err
			}
			if len(args) == 0 || len(args)%2 != 0 {
				return errors.New("give one or more FIELD VALUE pairs")
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := resolveOpenTurn(spFlags, 0, g)
			if err != nil {
				return err
			}
			if turnNo < 1 {
				return fmt.Errorf("game %q is on turn 0: corrections apply from turn 1", g.Name)
			}
			var fields []db.CorrectionField
			for i := 0; i < len(args); i += 2 {
				fields = append(fields, db.CorrectionField{Field: args[i], Value: args[i+1]})
			}

			// Check the new fields the way a run will apply them: on the world as
			// released, after the turn's corrections already stored.
			w, err := d.WorldStore(g.ID, turnNo-1).LoadWorld(ctx, "")
			if err != nil {
				return fmt.Errorf("load world: %w", err)
			}
			stored, err := d.Corrections(ctx, g.ID, turnNo, true)
			if err != nil {
				return err
			}
			if _, err := applyCorrections(w, stored); err != nil {
				return err
			}
			pending := make([]db.Correction, 0, len(fields))
			for _, f := range fields {
				pending = append(pending, db.Correction{SpeciesNo: *spSpecies, Field: f.Field, Value: f.Value})
			}
			changes, err := applyCorrections(w, pending)
			if err != nil {
				return err
			}

			ids, err := d.AddCorrections(ctx, g.ID, turnNo, *spSpecies, fields)
			if err != nil {
				return err
			}
			for i, id := range ids {
				fmt.Printf("emdar: game %d (%s) turn %d: correction %d: %s\n", g.ID, g.Name, turnNo, id, changes[i])
			}
			fmt.Printf("emdar: corrections apply when turn %d is run; run it again if a candidate exists\n", turnNo)
			return nil
		},
	}

	// correct list
	listFlags := ff.NewFlagSet("list").SetParent(correctFlags)
	listTurn := listFlags.IntLong("turn", 0, "Turn number (default: open turn)")
	listAll := listFlags.BoolLong("all", "Include withdrawn corrections")
	listCmd := &ff.Command{
		Name:      "list",
		Usage:     "emdar correct list --game ID_OR_NAME [--turn T] [--all]",
		ShortHelp: "List the corrections of a turn in the order runs apply them",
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
				turnNo = *listTurn
			} else if !g.HasOpenTurn {
				return fmt.Errorf("game %q has no open turn", g.Name)
			}
			cs, err := d.Corrections(ctx, g.ID, turnNo, !*listAll)
			if err != nil {
				return err
			}
			if len(cs) == 0 {
				fmt.Printf("emdar: game %d (%s) turn %d: no corrections\n", g.ID, g.Name, turnNo)
				return nil
			}
			fmt.Printf("%-6s %-4s %-7s %-10s %-20s %s\n", "ID", "TURN", "SPECIES", "FIELD", "VALUE", "STATE")
			for _, c := range cs {
				state := "active"
				if !c.IsActive {
					state = "withdrawn"
				}
				fmt.Printf("%-6d %-4d %-7d %-10s %-20s %s\n", c.ID, c.TurnNo, c.SpeciesNo, c.Field, c.Value, state)
			}
			return nil
		},
	}

	// correct withdraw
	wdFlags := ff.NewFlagSet("withdraw").SetParent(correctFlags)
	wdID := wdFlags.Int64Long("id", 0, "Correction ID")
	wdCmd := &ff.Command{
		Name:      "withdraw",
		Usage:     "emdar correct withdraw --game ID_OR_NAME --id N",
		ShortHelp: "Withdraw a correction of the open turn",
		Flags:     wdFlags,
		Exec: func(ctx context.Context, args []string) error {
			if err := requireFlags(wdFlags, "game", "id"); err != nil {
				return err
			}
			d, g, err := openDBAndGame(ctx, *dbPath, *gameRef)
			if err != nil {
				return err
			}
			defer d.Close()
			turnNo, err := d.WithdrawCorrection(ctx, g.ID, *wdID)
			if err != nil {
				return err
			}
			fmt.Printf("emdar: game %d (%s) turn %d: withdrew correction %d; run the turn again if a candidate exists\n",
				g.ID, g.Name, turnNo, *wdID)
			return nil
		},
	}

	return &ff.Command{
		Name:        "correct",
		Usage:       "emdar correct <species|list|withdraw> --game ID_OR_NAME ...",
		ShortHelp:   "Manage gamemaster corrections applied when the open turn runs",
		Flags:       correctFlags,
		Subcommands: []*ff.Command{spCmd, listCmd, wdCmd},
	}
}

// applyCorrections applies corrections to w in order and returns a line
// describing each change.
func applyCorrections(w *model.World, cs []db.Correction) ([]string, error) {
	var out []string
	for _, c := range cs {
		changes, err := engine.UpdateSpecies(w, []string{strconv.Itoa(c.SpeciesNo), c.Field, c.Value})
		if err != nil {
			if c.ID != 0 {
				return nil, fmt.Errorf("correction %d (species %d %s %s): %w", c.ID, c.SpeciesNo, c.Field, c.Value, err)
			}
			return nil, fmt.Errorf("species %d %s %s: %w", c.SpeciesNo, c.Field, c.Value, err)
		}
		for _, ch := range changes {
			out = append(out, fmt.Sprintf("species %d %s", c.SpeciesNo, ch))
		}
	}
	return out, nil
}
