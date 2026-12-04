package db_test

import (
	"testing"

	"github.com/mdhender/emdar/internal/model"
)

func TestMessagesReceivedRoundTrip(t *testing.T) {
	ctx := t.Context()
	d, g := contactGame(t)
	ws := d.WorldStore(g.ID, 1)
	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	hello := w.RecordMessageReceived(model.MessageReceived{SpeciesID: 1, SenderID: 2, SenderName: "Two", Text: "Hello,\n  world.\n"})
	missing := w.RecordMessageReceived(model.MessageReceived{SpeciesID: 1, SenderID: 2, SenderName: "Two"})
	reply := w.RecordMessageReceived(model.MessageReceived{SpeciesID: 2, SenderID: 1, SenderName: "One", Text: "Hi.\n"})
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}

	// A later phase of the turn keeps the turn's messages.
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	hello.Turn, missing.Turn, reply.Turn = 1, 1, 1
	if want := []model.MessageReceived{hello, missing, reply}; len(w.MessagesReceived) != 3 ||
		w.MessagesReceived[0] != want[0] || w.MessagesReceived[1] != want[1] || w.MessagesReceived[2] != want[2] {
		t.Errorf("messages reloaded = %+v, want %+v", w.MessagesReceived, want)
	}
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatalf("saving the reloaded turn again: %v", err)
	}

	// Reads are of one species and one turn.
	if ms, err := d.MessagesReceived(ctx, g.ID, 1, 1); err != nil || len(ms) != 2 || ms[0] != hello || ms[1] != missing {
		t.Errorf("species 1 messages = %+v, err %v", ms, err)
	}
	if ms, err := d.MessagesReceived(ctx, g.ID, 2, 1); err != nil || len(ms) != 1 || ms[0] != reply {
		t.Errorf("species 2 messages = %+v, err %v", ms, err)
	}
	if ms, err := d.MessagesReceived(ctx, g.ID, 1, 0); err != nil || len(ms) != 0 {
		t.Errorf("species 1 messages of turn 0 = %+v, err %v", ms, err)
	}

	// Discard removes them; a released turn keeps them, and a new turn
	// starts with none of its own while the old turn's stay readable.
	if err := d.DiscardTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	if ms, err := d.MessagesReceived(ctx, g.ID, 1, 1); err != nil || len(ms) != 0 {
		t.Errorf("after discard: %+v, err %v", ms, err)
	}
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	w.RecordMessageReceived(hello)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	w2, err := d.WorldStore(g.ID, 2).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(w2.MessagesReceived) != 0 {
		t.Errorf("turn 2 starts with messages: %+v", w2.MessagesReceived)
	}
	if ms, err := d.MessagesReceived(ctx, g.ID, 1, 1); err != nil || len(ms) != 1 || ms[0] != hello {
		t.Errorf("released turn 1 messages = %+v, err %v", ms, err)
	}
}
