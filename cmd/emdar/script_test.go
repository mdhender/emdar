package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScriptCLI runs a script against a real database: it reads the world
// as of released turns, and the species scope keeps other species out.
func TestScriptCLI(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join("..", "..", "testdata", "behaviour", "species.cfg")
	cli := func(args ...string) { t.Helper(); runCLI(t, append([]string{"--db-path", dir}, args...)...) }
	cliErr := func(args ...string) error {
		t.Helper()
		return runCLIErr(t, append([]string{"--db-path", dir}, args...)...)
	}
	write := func(name, src string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	cli("db", "create")
	cli("game", "create", "--name", "alpha", "--seed", "1001")
	cli("setup", "all", "--game", "alpha", "--config", cfg, "--release")
	cli("correct", "species", "--game", "alpha", "--species", "1", "mi", "15")
	cli("run", "turn", "--game", "alpha", "--default-orders", "--release")

	// Every check fails the script, and so the command, when it does not hold.
	gm := write("gm.star", `
def check(ok, what):
    if not ok:
        fail(what)

check(emdar.game.name == "alpha" and emdar.game.released_turn == 1, "game %s" % emdar.game)
check(emdar.args == ("x",), "args %s" % (emdar.args,))
check(emdar.species(1, as_of = 0).tech.mi == 10, "mi as of turn 0")
check(emdar.species(1).tech.mi == 15, "mi as of turn 1 after the correction")
home = emdar.colonies(1)[0]
check(home.kind == "home" and home.economy.spendable > 0, "home %s" % home)
sp = emdar.species(1)
scan = emdar.scan(sp.home.x, sp.home.y, sp.home.z, species = 1)
check(scan.planets[sp.home.pn - 1].lsn == 0, "home lsn")
check(len(emdar.scans(1)) >= 1, "scans")
check(len(emdar.colonies()) == 4 and len(emdar.systems()) > 4, "all species")
check(emdar.ships(1) == [] and emdar.turns()[1].released, "ships %s" % emdar.ships(1))
`)
	cli("script", "--game", "alpha", gm, "--", "x")

	own := write("own.star", `
if [s.no for s in emdar.species()] != [2]:
    fail("species scope")
emdar.species(1)
`)
	err := cliErr("script", "--game", "alpha", "--species", "2", own)
	if err == nil || !strings.Contains(err.Error(), "species 1 is not visible to species 2") {
		t.Errorf("species scope reading species 1: err = %v", err)
	}
	if err := cliErr("script", "--game", "alpha", "--species", "9", own); err == nil {
		t.Error("species 9 of a 4-species game: got nil error")
	}
}
