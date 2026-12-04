package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/model"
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
check("Scan of home star system" in emdar.log(1, as_of = 0), "turn 0 log")
check("Scan of home star system" not in emdar.log(1), "turn 1 log should not repeat turn 0")
`)
	cli("script", "--game", "alpha", gm, "--", "x")

	ownLog := write("own_log.star", `
if "Scan of home star system" not in emdar.log(as_of = 0):
    fail("species 2 turn 0 log missing home scan")
if "Bantustan" not in emdar.log(as_of = 0):
    fail("species 2 turn 0 log missing species name")
`)
	cli("script", "--game", "alpha", "--species", "2", ownLog)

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

// TestScriptVisitedOrderDoesNotUnlockScan verifies issue #4 end-to-end:
// submitting a VISITED order marks the star visited without unlocking
// emdar.scan, emdar.scans, or wormhole coordinates in a species scope.
func TestScriptVisitedOrderDoesNotUnlockScan(t *testing.T) {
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
	cli("game", "create", "--name", "beta", "--seed", "1001")
	cli("setup", "all", "--game", "beta", "--config", cfg, "--release")

	// Pick an unvisited star (prefer one with a wormhole) from turn 0.
	d, g, err := openDBAndGame(t.Context(), dir, "beta")
	if err != nil {
		t.Fatalf("open db and game: %v", err)
	}
	w, err := d.WorldStore(g.ID, 0).LoadWorld(t.Context(), gameIDString(g))
	d.Close()
	if err != nil {
		t.Fatalf("load turn 0: %v", err)
	}
	var target *model.System
	for _, s := range w.Systems {
		if model.ContactBit(s.VisitedBy, 0) {
			continue
		}
		if s.WormHere {
			target = s
			break
		}
		if target == nil {
			target = s
		}
	}
	if target == nil {
		t.Fatal("no unvisited star found for species 1")
	}

	tx, ty, tz := strconv.Itoa(target.X), strconv.Itoa(target.Y), strconv.Itoa(target.Z)
	ordersFile := write("sp1.ord", fmt.Sprintf("Start Jumps\n\tVisited %d %d %d\nEnd\n", target.X, target.Y, target.Z))
	cli("orders", "submit", "--game", "beta", "--species", "1", "--file", ordersFile)
	cli("run", "turn", "--game", "beta", "--default-orders", "--release")

	check := write("check.star", `
tx, ty, tz = int(emdar.args[0]), int(emdar.args[1]), int(emdar.args[2])
s = [s for s in emdar.systems() if s.x == tx and s.y == ty and s.z == tz][0]
if not s.visited:
    fail("expected visited to be True after VISITED order")
if s.wormhole != None:
    fail("wormhole leaked via VISITED order: %s" % (s.wormhole,))
for sc in emdar.scans():
    if sc.x == tx and sc.y == ty and sc.z == tz:
        fail("visited-only system appeared in emdar.scans()")
`)
	cli("script", "--game", "beta", "--species", "1", check, "--", tx, ty, tz)

	scanTarget := write("scan.star", `
emdar.scan(int(emdar.args[0]), int(emdar.args[1]), int(emdar.args[2]))
`)
	err = cliErr("script", "--game", "beta", "--species", "1", scanTarget, "--", tx, ty, tz)
	if err == nil || !strings.Contains(err.Error(), "has not scanned") {
		t.Errorf("emdar.scan on VISITED-only star: err = %v", err)
	}
}

// TestScriptScanUsesLastScannedTurn verifies issue #3 end-to-end:
// in a species scope, emdar.scan and emdar.scans return planet data from the
// turn the species last scanned the system, and update when re-scanned.
func TestScriptScanUsesLastScannedTurn(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join("..", "..", "testdata", "behaviour", "species.cfg")
	cli := func(args ...string) { t.Helper(); runCLI(t, append([]string{"--db-path", dir}, args...)...) }
	write := func(name, src string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}

	cli("db", "create")
	cli("game", "create", "--name", "gamma", "--seed", "1001")
	cli("setup", "all", "--game", "gamma", "--config", cfg, "--release")
	// Turn 1: build a scout ship at species 1's home planet without scanning.
	// Home planet's econ_efficiency changes from 0 (turn 0) to > 0 (turn 1).
	t1Orders := write("sp1_t1.ord", "START PRODUCTION\n\tPRODUCTION PL Optimus\n\tBUILD PB Scout\nEND\n")
	cli("orders", "submit", "--game", "gamma", "--species", "1", "--file", t1Orders)
	cli("run", "turn", "--game", "gamma", "--default-orders", "--release")

	checkStale := write("stale.star", `
sp = emdar.species(1)
sc = emdar.scan(sp.home.x, sp.home.y, sp.home.z, as_of = 1)
if sc.scanned_turn != 0:
    fail("expected scanned_turn 0, got %s" % (sc.scanned_turn,))
hp = [p for p in sc.planets if p.pn == sp.home.pn][0]
if hp.econ_efficiency == 0:
    fail("expected as_of turn 1 econ_efficiency > 0 for own populated home planet")
other = [p for p in sc.planets if p.pn != sp.home.pn][0]
if other.econ_efficiency != None:
    fail("uncolonized planet leaked econ_efficiency: %s" % (other.econ_efficiency,))
`)
	cli("script", "--game", "gamma", "--species", "1", checkStale)

	// GM scope sees turn 1's updated econ_efficiency.
	checkGM := write("gm.star", `
sp = emdar.species(1)
sc = emdar.scan(sp.home.x, sp.home.y, sp.home.z, species = 1, as_of = 1)
if sc.scanned_turn != 0:
    fail("expected gm scanned_turn 0, got %s" % (sc.scanned_turn,))
hp = [p for p in sc.planets if p.pn == sp.home.pn][0]
if hp.econ_efficiency == 0:
    fail("expected non-zero econ_efficiency at turn 1 in GM scope")
`)
	cli("script", "--game", "gamma", checkGM)

	// Turn 2: run SCAN with the new scout ship and verify the scan refreshes to turn 2,
	// while as_of = 1 still reflects turn 0.
	t2Orders := write("sp1_t2.ord", "START PRE-DEPARTURE\n\tSCAN PB Scout\nEND\n")
	cli("orders", "submit", "--game", "gamma", "--species", "1", "--file", t2Orders)
	cli("run", "turn", "--game", "gamma", "--default-orders", "--release")

	checkFresh := write("fresh.star", `
sp = emdar.species(1)
sc2 = emdar.scan(sp.home.x, sp.home.y, sp.home.z, as_of = 2)
if sc2.scanned_turn != 2:
    fail("expected scanned_turn 2 after Scan order, got %s" % (sc2.scanned_turn,))
hp2 = [p for p in sc2.planets if p.pn == sp.home.pn][0]
if hp2.econ_efficiency == 0:
    fail("expected refreshed turn 2 econ_efficiency > 0")
sc1 = emdar.scan(sp.home.x, sp.home.y, sp.home.z, as_of = 1)
if sc1.scanned_turn != 0:
    fail("expected historical as_of = 1 scanned_turn 0, got %s" % (sc1.scanned_turn,))
`)
	cli("script", "--game", "gamma", "--species", "1", checkFresh)
}
