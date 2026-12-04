package behaviour_test

import (
	"bytes"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

// TestCloseTurn checks the close-the-turn step (#78) in every game: a turn
// starts with no interspecies transactions and with no event of an earlier
// turn in a log, so a transaction is acted on in one turn only and a turn's
// report holds only that turn's events.
func TestCloseTurn(t *testing.T) {
	carried, logged := 0, 0
	for _, g := range allGames(t) {
		t.Run(g.Name, func(t *testing.T) {
			var last *model.World // the state at the end of the turn before
			play(t, g, func(s step) {
				if s.phase == engine.PhaseLocations {
					if n := len(s.before.Transactions); n != 0 {
						t.Errorf("%s/t%d starts with %d transactions", s.game, s.turn, n)
					}
				}
				if s.phase != engine.PhaseFinish {
					return
				}
				for _, sp := range s.after.Species {
					if last == nil {
						continue
					}
					old := last.SpeciesByNumber(sp.ID).Log
					if len(old) == 0 {
						continue
					}
					logged++
					if bytes.Contains(sp.Log, old) {
						t.Errorf("%s/t%d: SP %d's log still holds the log of turn %d", s.game, s.turn, sp.ID, s.turn-1)
					}
				}
				if s.turn < len(g.Turns) {
					carried += len(s.after.Transactions)
				}
				last = s.after
			})
		})
	}
	// The check means something only if turns ended with transactions and
	// logs to clear.
	if carried == 0 || logged == 0 {
		t.Errorf("the games ended turns with %d transactions and %d logs to clear; want some of each", carried, logged)
	}
}

// TestCloseTurnEmptiesLogsAndTransactions checks the step itself, in memory:
// internal/db keeps logs, transactions and knowledge events with their turn,
// so the step is never saved back into a turn.
func TestCloseTurnEmptiesLogsAndTransactions(t *testing.T) {
	g := loadGame(t, "orders-postarrival")
	eng := newEngine(t, engine.DefaultSeed)
	setUp(t, eng, g)
	for _, phase := range engine.PhaseNames() {
		if err := eng.RunPhase(t.Context(), phase, g.Turns[0]); err != nil {
			t.Fatal(err)
		}
	}
	before, err := eng.LoadWorld(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Transactions) == 0 || len(before.Species[0].Log) == 0 {
		t.Fatalf("turn 1 ended with %d transactions and a log of %d bytes; want both", len(before.Transactions), len(before.Species[0].Log))
	}
	after, err := eng.LoadWorld(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	engine.CloseTurn(after)
	if n := len(after.Transactions); n != 0 {
		t.Errorf("%d transactions after the step", n)
	}
	if n := len(after.SystemScans) + len(after.WormholeDests) + len(after.SystemVisits) + len(after.SpeciesContacts) +
		len(after.AlienColoniesSeen) + len(after.AlienShipsSeen) + len(after.TelescopeNotices) + len(after.MessagesReceived); n != 0 {
		t.Errorf("%d knowledge events after the step", n)
	}
	for _, sp := range after.Species {
		if len(sp.Log) != 0 {
			t.Errorf("SP %d's log after the step: %d bytes", sp.ID, len(sp.Log))
		}
	}
	// Nothing else changes.
	for i, sp := range after.Species {
		if speciesState(sp) != speciesState(before.Species[i]) {
			t.Errorf("SP %d changed in the step", sp.ID)
		}
	}
	for i, s := range after.Systems {
		if s.VisitedBy != before.Systems[i].VisitedBy {
			t.Errorf("system %d %d %d: VisitedBy changed in the step", s.X, s.Y, s.Z)
		}
	}
}
