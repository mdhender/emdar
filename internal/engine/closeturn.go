package engine

import (
	"context"

	"github.com/mdhender/emdar/internal/model"
)

// CloseTurn prepares the game for its next turn (#78): it empties every
// species' event log and the list of interspecies transactions, which belong
// to the turn that has just been reported. Call it once after a turn's
// reports are rendered, and once after setup, before the first turn's orders
// are made. The C engine left this to the gamemaster's cleanup script
// (bash/fhclean), which deleted the logs and interspecies.dat.
//
// The server's database keeps both with their turn, so a world loaded for a
// new turn has neither (internal/data/serverdb); do not call CloseTurn there,
// where it would empty the open turn's log.
func (e *Engine) CloseTurn(ctx context.Context) error {
	w, err := e.LoadWorld(ctx)
	if err != nil {
		return err
	}
	CloseTurn(w)
	return e.IngestWorld(ctx, w)
}

// CloseTurn applies the step CloseTurn describes to w in memory.
func CloseTurn(w *model.World) {
	for _, sp := range w.Species {
		sp.Log = nil
	}
	w.Transactions = nil
	w.SystemScans = nil
	w.WormholeDests = nil
}
