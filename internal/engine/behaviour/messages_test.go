package behaviour_test

import (
	"bytes"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

// TestMessagesReceived checks the received-message events (#23) in every
// game: finish records one for each MESSAGE transaction to a species, dated
// to the turn, naming the sender and holding the text sent, and the
// recipient's log shows each one as delivered.
func TestMessagesReceived(t *testing.T) {
	count := 0
	for _, g := range allGames(t) {
		t.Run(g.Name, func(t *testing.T) {
			play(t, g, func(s step) {
				added := s.after.MessagesReceived[len(s.before.MessagesReceived):]
				if s.phase != engine.PhaseFinish {
					if len(added) != 0 {
						t.Errorf("%s: messages recorded outside finish: %+v", s, added)
					}
					return
				}
				var sent []model.Transaction
				for _, tr := range s.before.Transactions {
					if tr.Type == model.MessageToSpecies {
						sent = append(sent, tr)
					}
				}
				if len(added) != len(sent) {
					t.Fatalf("%s: %d messages sent, %d recorded", s, len(sent), len(added))
				}
				for _, m := range added {
					count++
					if m.Turn != s.turn || m.SpeciesID == m.SenderID || m.SenderName != s.after.SpeciesByNumber(m.SenderID).Name {
						t.Errorf("%s: message %+v", s, m)
					}
					found := false
					for _, tr := range sent {
						found = found || (tr.Number1 == m.SenderID && tr.Number2 == m.SpeciesID && s.before.Messages[tr.Value] == m.Text)
					}
					if !found {
						t.Errorf("%s: message %+v matches no MESSAGE transaction", s, m)
					}
					shown := "\n  You received the following message from SP " + m.SenderName + ":\n\n" + m.Text + "\n  *** End of Message ***\n\n"
					if !bytes.Contains(s.after.SpeciesByNumber(m.SpeciesID).Log, []byte(shown)) {
						t.Errorf("%s: SP %d's log does not show message %d", s, m.SpeciesID, m.Seq)
					}
				}
			})
		})
	}
	t.Logf("messages: %d", count)
	if count == 0 {
		t.Error("the games delivered no messages; want some")
	}
}
