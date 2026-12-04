package db_test

import (
	"errors"
	"testing"

	"github.com/mdhender/emdar/internal/cerrs"
	"github.com/mdhender/emdar/internal/db"
)

func TestCorrections(t *testing.T) {
	ctx := t.Context()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	g, err := d.CreateGame(ctx, "Alpha", "", 1111)
	if err != nil {
		t.Fatal(err)
	}
	for spNo := 1; spNo <= 2; spNo++ {
		if _, err := d.EnsureSpecies(ctx, g.ID, spNo); err != nil {
			t.Fatal(err)
		}
	}
	gv := []db.CorrectionField{{Field: "gv", Value: "9"}}

	// Turn 0 is setup: no run applies corrections to it.
	if _, err := d.AddCorrections(ctx, g.ID, 0, 1, gv); err == nil {
		t.Fatal("AddCorrections on turn 0: got nil error")
	}
	if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AddCorrections(ctx, g.ID, 0, 1, gv); err == nil {
		t.Fatal("AddCorrections on released turn 0: got nil error")
	}
	if _, err := d.AddCorrections(ctx, g.ID, 1, 3, gv); !errors.Is(err, cerrs.ErrNotExist) {
		t.Fatalf("AddCorrections for missing species: got %v, want ErrNotExist", err)
	}
	if _, err := d.AddCorrections(ctx, g.ID, 1, 1, nil); err == nil {
		t.Fatal("AddCorrections with no fields: got nil error")
	}

	ids, err := d.AddCorrections(ctx, g.ID, 1, 2, []db.CorrectionField{{Field: "ml", Value: "7"}, {Field: "gv", Value: "8"}})
	if err != nil {
		t.Fatal(err)
	}
	more, err := d.AddCorrections(ctx, g.ID, 1, 1, gv)
	if err != nil {
		t.Fatal(err)
	}
	ids = append(ids, more...)
	if len(ids) != 3 || ids[0] >= ids[1] || ids[1] >= ids[2] {
		t.Fatalf("ids = %v, want three increasing ids", ids)
	}

	// Discarding the candidate keeps corrections: they are not world rows.
	if err := d.DiscardTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	cs, err := d.Corrections(ctx, g.ID, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		sp           int
		field, value string
	}{{2, "ml", "7"}, {2, "gv", "8"}, {1, "gv", "9"}}
	if len(cs) != len(want) {
		t.Fatalf("Corrections = %d rows, want %d", len(cs), len(want))
	}
	for i, c := range cs {
		if c.ID != ids[i] || c.TurnNo != 1 || c.SpeciesNo != want[i].sp || c.Field != want[i].field ||
			c.Value != want[i].value || !c.IsActive {
			t.Fatalf("correction %d = %+v, want id %d %+v", i, c, ids[i], want[i])
		}
	}

	// Withdrawing leaves the record but drops it from the active list.
	if turnNo, err := d.WithdrawCorrection(ctx, g.ID, ids[1]); err != nil || turnNo != 1 {
		t.Fatalf("WithdrawCorrection = %d, %v; want 1, nil", turnNo, err)
	}
	if _, err := d.WithdrawCorrection(ctx, g.ID, ids[1]); err == nil {
		t.Fatal("WithdrawCorrection twice: got nil error")
	}
	if _, err := d.WithdrawCorrection(ctx, g.ID, 9999); !errors.Is(err, cerrs.ErrNotExist) {
		t.Fatalf("WithdrawCorrection missing: got %v, want ErrNotExist", err)
	}
	if cs, _ := d.Corrections(ctx, g.ID, 1, true); len(cs) != 2 {
		t.Fatalf("active corrections = %d, want 2", len(cs))
	}
	all, err := d.Corrections(ctx, g.ID, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[1].IsActive {
		t.Fatalf("all corrections = %+v, want 3 with the second withdrawn", all)
	}

	// Once the turn is released its corrections are history and never change.
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WithdrawCorrection(ctx, g.ID, ids[0]); !errors.Is(err, db.ErrTurnReleased) {
		t.Fatalf("WithdrawCorrection on released turn: got %v, want ErrTurnReleased", err)
	}
	if _, err := d.AddCorrections(ctx, g.ID, 1, 1, gv); !errors.Is(err, db.ErrTurnReleased) {
		t.Fatalf("AddCorrections on released turn: got %v, want ErrTurnReleased", err)
	}
	if cs, _ := d.Corrections(ctx, g.ID, 1, true); len(cs) != 2 {
		t.Fatalf("released turn corrections = %d, want 2", len(cs))
	}
}
