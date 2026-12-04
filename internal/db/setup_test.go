package db_test

import (
	"errors"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/engine"
)

func TestSaveSetupRefusesReleasedTurn(t *testing.T) {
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
	w, err := engine.GenerateGalaxy(g.Seed, engine.GalaxyOptions{Species: 3})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSetup(ctx, g.ID, w); err != nil {
		t.Fatalf("SaveSetup on open turn 0: %v", err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSetup(ctx, g.ID, w); !errors.Is(err, db.ErrTurnReleased) {
		t.Fatalf("SaveSetup on released turn 0: got %v, want ErrTurnReleased", err)
	}
}
