package db_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/model"
)

// contactGame makes a game whose two species have not met, releases turn 0,
// and returns the database and the game.
func contactGame(t *testing.T) (*db.DB, *db.Game) {
	t.Helper()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	g, err := d.CreateGame(t.Context(), "contacts", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SaveSetup(t.Context(), g.ID, knowledgeTestWorld()); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(t.Context(), g.ID, 0); err != nil {
		t.Fatal(err)
	}
	return d, g
}

func met(w *model.World, sp, other int) bool {
	return model.ContactBit(w.SpeciesByNumber(sp).Contact, other-1)
}

func TestSpeciesContactsRoundTrip(t *testing.T) {
	ctx := t.Context()
	d, g := contactGame(t)
	ws := d.WorldStore(g.ID, 1)

	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if met(w, 1, 2) || met(w, 2, 1) || len(w.SpeciesContacts) != 0 {
		t.Fatalf("turn 1 starts with contacts: %+v", w.SpeciesContacts)
	}

	// A first meeting is recorded, one way only; meeting again records nothing.
	if !w.RecordContact(w.SpeciesByNumber(1), 2, 1, model.ContactSector) {
		t.Fatal("species 1's first meeting with 2 was not recorded")
	}
	if w.RecordContact(w.SpeciesByNumber(1), 2, 1, model.ContactCombat) {
		t.Fatal("a repeat meeting was recorded")
	}
	if met(w, 2, 1) {
		t.Fatal("species 2 met species 1 without its own event")
	}
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}

	// A later phase of the same turn keeps the turn's events.
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(w.SpeciesContacts) != 1 || w.SpeciesContacts[0].Source != model.ContactSector || !met(w, 1, 2) {
		t.Fatalf("turn 1 reloaded: events %+v, met %v", w.SpeciesContacts, met(w, 1, 2))
	}
	w.RecordContact(w.SpeciesByNumber(2), 1, 1, model.ContactCombat)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatalf("saving the reloaded turn again: %v", err)
	}

	for _, tc := range []struct {
		sp, turn int
		want     string
	}{{1, 0, ""}, {1, 1, "[2 Two @1 sector]"}, {2, 1, "[1 One @1 combat]"}} {
		cs, err := d.SpeciesContacts(ctx, g.ID, tc.sp, tc.turn)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, c := range cs {
			got = append(got, fmt.Sprintf("[%d %s @%d %s]", c.ContactID, c.ContactName, c.Turn, c.Source))
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("SpeciesContacts(%d) as of %d = %v, want %q", tc.sp, tc.turn, got, tc.want)
		}
	}
}

func TestSpeciesContactsDiscardAndRelease(t *testing.T) {
	ctx := t.Context()
	d, g := contactGame(t)
	ws := d.WorldStore(g.ID, 1)
	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	w.RecordContact(w.SpeciesByNumber(1), 2, 1, model.ContactSector)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}

	if err := d.DiscardTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if met(w, 1, 2) || len(w.SpeciesContacts) != 0 {
		t.Fatalf("after discard: met %v, events %+v", met(w, 1, 2), w.SpeciesContacts)
	}

	w.RecordContact(w.SpeciesByNumber(1), 2, 1, model.ContactCombat)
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
	if !met(w2, 1, 2) || len(w2.SpeciesContacts) != 0 {
		t.Fatalf("turn 2: met %v, events %+v", met(w2, 1, 2), w2.SpeciesContacts)
	}
	cs, err := d.SpeciesContacts(ctx, g.ID, 1, 2)
	if err != nil || len(cs) != 1 || cs[0].Source != model.ContactCombat || cs[0].Turn != 1 {
		t.Fatalf("contacts as of 2 = %+v, err %v", cs, err)
	}
}

// TestSpeciesContactsRefuseUnrecorded checks that the store refuses a world
// whose Contact bits and contact events disagree.
func TestSpeciesContactsRefuseUnrecorded(t *testing.T) {
	ctx := t.Context()
	d, g := contactGame(t)
	ws := d.WorldStore(g.ID, 1)
	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	w.RecordContact(w.SpeciesByNumber(2), 1, 1, model.ContactSector)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(w *model.World)
		want   string
	}{
		{"bit without an event", func(w *model.World) { model.SetSpeciesBit(&w.SpeciesByNumber(1).Contact, 2) }, "no contact event"},
		{"event without a bit", func(w *model.World) {
			w.SpeciesContacts = append(w.SpeciesContacts, model.SpeciesContact{SpeciesID: 1, ContactID: 2, Source: model.ContactSector})
		}, "bit is clear"},
		{"a second first contact", func(w *model.World) {
			w.SpeciesContacts = append(w.SpeciesContacts, model.SpeciesContact{SpeciesID: 2, ContactID: 1, Source: model.ContactCombat})
		}, "write contact"},
		{"a cleared bit", func(w *model.World) { w.SpeciesByNumber(2).Contact = [model.NumContactWords]uint32{} }, "bit is clear"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := ws.LoadWorld(ctx, "")
			if err != nil {
				t.Fatal(err)
			}
			tc.change(w)
			if err := ws.IngestWorld(ctx, "", w); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("IngestWorld: err = %v, want one containing %q", err, tc.want)
			}
		})
	}
}

func TestSpeciesViewHoldsOnlyTheSpecies(t *testing.T) {
	ctx := t.Context()
	d, g := contactGame(t)
	v, err := d.SpeciesView(ctx, g.ID, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Species) != 1 || v.Species[0].ID != 2 || v.Species[0].Name != "Two" {
		t.Fatalf("view species = %+v, want only species 2", v.Species)
	}
	if v, err := d.SpeciesView(ctx, g.ID, 9, 0); err != nil || v != nil {
		t.Errorf("view of a species not in the game = %v, %v; want nil", v, err)
	}
}
