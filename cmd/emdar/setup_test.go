package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/db"
)

// writeSpeciesCfg writes a species config with one section per homeworld
// name and returns its path.
func writeSpeciesCfg(t *testing.T, homeworlds ...string) string {
	t.Helper()
	var b strings.Builder
	for i, hw := range homeworlds {
		fmt.Fprintf(&b, "species\nname Species%c\nhomeworld %s\ngovtname Governor\ngovttype Technocracy\nml 3\ngv 4\nls 4\nbi 4\nemail s%d@example.com\n\n",
			'A'+i, hw, i)
	}
	path := filepath.Join(t.TempDir(), "species.cfg")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestSetupAllAtomic checks that a failed setup all leaves the game as game
// create left it, that a retry replaces an earlier setup completely, and
// that setup all makes the same world as the step-by-step commands (#1).
func TestSetupAllAtomic(t *testing.T) {
	dir := t.TempDir()
	ctx := t.Context()
	cli := func(args ...string) { t.Helper(); runCLI(t, append([]string{"--db-path", dir}, args...)...) }
	cliErr := func(args ...string) error {
		t.Helper()
		return runCLIErr(t, append([]string{"--db-path", dir}, args...)...)
	}
	good4 := writeSpeciesCfg(t, "Homeworld One", "Homeworld Two", "Homeworld Three", "Homeworld Four")
	good3 := writeSpeciesCfg(t, "Homeworld One", "Homeworld Two", "Homeworld Three")
	// The fourth species fails validation after the galaxy and the first
	// three species would have been made.
	bad := writeSpeciesCfg(t, "Homeworld One", "Homeworld Two", "Homeworld Three", "Dusk")

	cli("db", "create")
	cli("game", "create", "--name", "alpha", "--seed", "1001")
	cli("game", "create", "--name", "steps", "--seed", "1001")

	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	game := func(name string) *db.Game {
		t.Helper()
		g, err := d.GameByName(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	untouched := func(why string) {
		t.Helper()
		g := game("alpha")
		if g.HasGalaxy || g.SpeciesCount != 0 || !g.HasOpenTurn || g.OpenTurn != 0 || g.State != db.GameSetup {
			t.Fatalf("%s: game = galaxy %v, species %d, open turn %v/%d, state %s; want it as created",
				why, g.HasGalaxy, g.SpeciesCount, g.HasOpenTurn, g.OpenTurn, g.State)
		}
	}

	// A failed setup writes nothing.
	if err := cliErr("setup", "all", "--game", "alpha", "--config", bad, "--release"); err == nil {
		t.Fatal("setup all with a bad homeworld: got nil error")
	}
	untouched("after a failed setup")
	if err := cliErr("setup", "all", "--game", "alpha", "--config", good4, "--stars", "1"); err == nil {
		t.Fatal("setup all with too few stars: got nil error")
	}
	untouched("after a failed galaxy")

	// A setup of four, then a retry with three, leaves exactly three.
	cli("setup", "all", "--game", "alpha", "--config", good4)
	if g := game("alpha"); !g.HasGalaxy || g.SpeciesCount != 4 {
		t.Fatalf("after setup of 4: galaxy %v, species %d", g.HasGalaxy, g.SpeciesCount)
	}
	if err := cliErr("setup", "all", "--game", "alpha", "--config", bad); err == nil {
		t.Fatal("setup all with a bad homeworld over a good setup: got nil error")
	}
	if g := game("alpha"); g.SpeciesCount != 4 {
		t.Fatalf("a failed retry changed the setup: species %d, want 4", g.SpeciesCount)
	}
	cli("setup", "all", "--game", "alpha", "--config", good3, "--release")
	if g := game("alpha"); g.SpeciesCount != 3 || g.OpenTurn != 1 {
		t.Fatalf("after retry with 3: species %d, open turn %d; want 3, 1", g.SpeciesCount, g.OpenTurn)
	}
	if err := cliErr("setup", "all", "--game", "alpha", "--config", good3); err == nil {
		t.Fatal("setup all after turn 0 is released: got nil error")
	}

	// The same seed and config through the step-by-step commands make the
	// same world.
	cli("setup", "galaxy", "--game", "steps", "--species", "3")
	cli("setup", "templates", "--game", "steps")
	cli("setup", "species", "--game", "steps", "--config", good3)
	atomic, err := d.WorldStore(game("alpha").ID, 0).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	steps, err := d.WorldStore(game("steps").ID, 0).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(atomic, steps) {
		t.Fatal("setup all made a different world from setup galaxy, templates and species")
	}
}
