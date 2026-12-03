package main

import (
	"path/filepath"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/peterbourgon/ff/v4"
)

func runCLI(t *testing.T, args ...string) {
	t.Helper()
	rootFlags := ff.NewFlagSet("emdar")
	dbPath := rootFlags.StringLong("db-path", ".", "Directory containing emdar.db")
	rootCmd := &ff.Command{
		Name:  "emdar",
		Flags: rootFlags,
		Subcommands: []*ff.Command{
			newDBCmd(rootFlags, dbPath),
			newGameCmd(rootFlags, dbPath),
			newSetupCmd(rootFlags, dbPath),
			newOrdersCmd(rootFlags, dbPath),
			newRunCmd(rootFlags, dbPath),
			newTurnCmd(rootFlags, dbPath),
			newReportCmd(rootFlags, dbPath),
			newViewCmd(rootFlags, dbPath),
			newVersionCmd(rootFlags),
		},
	}
	if err := rootCmd.ParseAndRun(t.Context(), args); err != nil {
		t.Fatalf("emdar %v: %v", args, err)
	}
}

func TestMultiGameCLI(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join("..", "..", "testdata", "behaviour", "species.cfg")
	rptOut := filepath.Join(dir, "reports")

	// Initialize one temporal database for multiple games.
	runCLI(t, "--db-path", dir, "db", "create")
	runCLI(t, "--db-path", dir, "db", "info")

	// Create and set up two independent games.
	runCLI(t, "--db-path", dir, "game", "create", "--name", "alpha", "--seed", "1001")
	runCLI(t, "--db-path", dir, "game", "create", "--name", "beta", "--seed", "2002")

	runCLI(t, "--db-path", dir, "setup", "all", "--game", "alpha", "--config", cfg, "--species", "9", "--release")
	runCLI(t, "--db-path", dir, "setup", "all", "--game", "beta", "--config", cfg, "--species", "9", "--release")

	// Run turn 1 for alpha as a candidate, discard it, then re-run and release.
	runCLI(t, "--db-path", dir, "orders", "generate", "--game", "alpha", "--submit")
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "alpha")
	runCLI(t, "--db-path", dir, "turn", "discard", "--game", "alpha")
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "alpha", "--release")

	// Run turns 1 and 2 for beta with --default-orders --release.
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "beta", "--default-orders", "--release")
	runCLI(t, "--db-path", dir, "run", "turn", "--game", "beta", "--default-orders", "--release")

	// Export reports and inspect views across games and historical turns.
	runCLI(t, "--db-path", dir, "report", "write", "--game", "alpha", "--turn", "1", "--out", rptOut)
	runCLI(t, "--db-path", dir, "view", "stats", "--game", "beta", "--turn", "0")
	runCLI(t, "--db-path", dir, "view", "stats", "--game", "beta", "--turn", "2")
	runCLI(t, "--db-path", dir, "game", "list")

	// Verify final DB state.
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	a, err := d.GameByName(t.Context(), "alpha")
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.GameByName(t.Context(), "beta")
	if err != nil {
		t.Fatal(err)
	}
	if a.ReleasedTurn != 1 || a.OpenTurn != 2 {
		t.Fatalf("alpha turns: released=%d open=%d, want 1, 2", a.ReleasedTurn, a.OpenTurn)
	}
	if b.ReleasedTurn != 2 || b.OpenTurn != 3 {
		t.Fatalf("beta turns: released=%d open=%d, want 2, 3", b.ReleasedTurn, b.OpenTurn)
	}
}
