package behaviour_test

import (
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

// TestSpeciesContacts checks the contact events (#20) in every game: setup
// records none, and during a turn a contact event appears only in a combat
// phase (an enmity declared after a surprise attack) or in finish (sharing a
// sector), once per pair, for a species not met before, dated to the turn.
func TestSpeciesContacts(t *testing.T) {
	sources := map[model.ContactSource]int{}
	for _, g := range allGames(t) {
		t.Run(g.Name, func(t *testing.T) {
			if w0 := startWorld(t, g); len(w0.SpeciesContacts) != 0 {
				t.Errorf("setup recorded contacts: %+v", w0.SpeciesContacts)
			}
			play(t, g, func(s step) {
				for i, c := range s.before.SpeciesContacts {
					if s.after.SpeciesContacts[i] != c {
						t.Errorf("%s: contact event %d changed from %+v to %+v", s, i, c, s.after.SpeciesContacts[i])
					}
				}
				allowed := map[string]model.ContactSource{
					engine.PhaseCombat: model.ContactCombat,
					engine.PhaseStrike: model.ContactCombat,
					engine.PhaseFinish: model.ContactSector,
				}
				for _, c := range s.after.SpeciesContacts[len(s.before.SpeciesContacts):] {
					sources[c.Source]++
					if src, ok := allowed[s.phase]; !ok || c.Source != src {
						t.Errorf("%s: unexpected contact event %+v", s, c)
					}
					if c.Turn != s.turn {
						t.Errorf("%s: contact event %+v is dated turn %d", s, c, c.Turn)
					}
					sp := s.before.SpeciesByNumber(c.SpeciesID)
					if sp == nil || c.ContactID == c.SpeciesID || model.ContactBit(sp.Contact, c.ContactID-1) {
						t.Errorf("%s: contact event %+v for a species already met, itself, or no species", s, c)
					}
				}
			})
		})
	}
	t.Logf("contact events by source: %v", sources)
	if sources[model.ContactSector] == 0 {
		t.Errorf("the games recorded no %q contacts; want some", model.ContactSector)
	}
}
