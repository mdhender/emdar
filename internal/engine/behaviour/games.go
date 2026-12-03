// Package behaviour holds the games fh's behaviour suite (#60) plays: four
// turns of fh's default orders and every hand-order scenario in
// testdata/scenarios, all set up from the species configuration in
// testdata/behaviour. The suite itself is this package's tests. The games are
// exported so that another store's tests can play the same ones, as the
// server database's do (#95).
package behaviour

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mdhender/emdar/internal/config"
	"github.com/mdhender/emdar/internal/engine"
)

// Every game starts from the same setup: `create galaxy --num-species=9`,
// the home system templates, and the species of species.cfg at least six
// parsecs apart.
const (
	GalaxySpecies = 9
	SpeciesRadius = 6
)

// DefaultGame is the name of the game whose species play fh's default orders
// (`fh create orders`) for DefaultTurns turns.
const (
	DefaultGame  = "default-orders"
	DefaultTurns = 4
)

// Game is one game the suite plays: a starting state and each turn's orders.
type Game struct {
	Name string
	// Setup lists the `fh update` argument lists applied to the start state
	// before turn 1 (a scenario's setup.txt).
	Setup [][]string
	// Turns holds each turn's orders. A nil entry is a turn of default
	// orders, which fh creates at the start of the turn.
	Turns []engine.Orders
}

// The committed inputs, relative to the root of the repository.
func speciesConfig(root string) string {
	return filepath.Join(root, "testdata", "behaviour", "species.cfg")
}
func scenariosDir(root string) string { return filepath.Join(root, "testdata", "scenarios") }

// NoOrdersNote returns the gamemaster's note to a species given default
// orders. root is the root of the repository.
func NoOrdersNote(root string) ([]byte, error) {
	return os.ReadFile(filepath.Join(root, "tools", "noorders.txt"))
}

// AllGames returns the default-orders game and every scenario under
// testdata/scenarios, in name order. root is the root of the repository.
func AllGames(root string) ([]Game, error) {
	def, err := LoadGame(root, DefaultGame)
	if err != nil {
		return nil, err
	}
	games := []Game{def}
	entries, err := os.ReadDir(scenariosDir(root))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		g, err := LoadGame(root, e.Name())
		if err != nil {
			return nil, err
		}
		games = append(games, g)
	}
	return games, nil
}

// LoadGame reads the named game's orders and setup: a scenario's from
// testdata/scenarios/<name>, where its turns are its t<K> directories, or
// the scenario directory itself for a one-turn scenario. The default-orders
// game has no files.
func LoadGame(root, name string) (Game, error) {
	if name == DefaultGame {
		return Game{Name: name, Turns: make([]engine.Orders, DefaultTurns)}, nil
	}
	dir := filepath.Join(scenariosDir(root), name)
	g := Game{Name: name}
	for k := 1; ; k++ {
		td := filepath.Join(dir, fmt.Sprintf("t%d", k))
		if _, err := os.Stat(td); err != nil {
			break
		}
		orders, err := readOrders(td)
		if err != nil {
			return g, err
		}
		g.Turns = append(g.Turns, orders)
	}
	if len(g.Turns) == 0 {
		orders, err := readOrders(dir)
		if err != nil {
			return g, err
		}
		g.Turns = append(g.Turns, orders)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "setup.txt")); err == nil {
		for line := range strings.Lines(string(b)) {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			g.Setup = append(g.Setup, strings.Fields(line))
		}
	}
	return g, nil
}

// readOrders reads the sp0X.ord files in dir, keyed by species number.
func readOrders(dir string) (engine.Orders, error) {
	orders := engine.Orders{}
	for n := 1; n <= 4; n++ {
		b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("sp%02d.ord", n)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		orders[n] = b
	}
	if len(orders) == 0 {
		return nil, fmt.Errorf("%s: no order files", dir)
	}
	return orders, nil
}

// Species returns the configurations of the species every game is set up
// with. root is the root of the repository.
func Species(root string) ([]*config.SpeciesConfig, error) {
	return config.ReadSpecies(speciesConfig(root))
}

// SetUp creates g's starting state in eng's game as a gamemaster does with
// fh: the galaxy, the home system templates and the species, then the game's
// setup.txt through `fh update species`. root is the root of the repository.
func SetUp(ctx context.Context, eng *engine.Engine, g Game, root string) error {
	if _, err := eng.CreateGalaxy(ctx, engine.GalaxyOptions{Species: GalaxySpecies}); err != nil {
		return err
	}
	if err := eng.CreateHomeSystemTemplates(ctx); err != nil {
		return err
	}
	cfgs, err := Species(root)
	if err != nil {
		return err
	}
	if _, err := eng.CreateSpecies(ctx, cfgs, SpeciesRadius); err != nil {
		return err
	}
	for _, args := range g.Setup {
		if len(args) < 2 || args[0] != "update" || args[1] != "species" {
			return fmt.Errorf("%s: setup %q: only `update species N ...` is supported", g.Name, strings.Join(args, " "))
		}
		if _, err := eng.UpdateSpecies(ctx, args[2:]); err != nil {
			return fmt.Errorf("%s: setup %q: %w", g.Name, strings.Join(args, " "), err)
		}
	}
	return nil
}
