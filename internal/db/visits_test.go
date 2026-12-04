package db_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mdhender/emdar/internal/db"
	"github.com/mdhender/emdar/internal/model"
)

// visitGame makes a game whose turn 0 has each species visit its home
// system, releases turn 0, and returns the database and the game.
func visitGame(t *testing.T) (*db.DB, *db.Game) {
	t.Helper()
	d, err := db.OpenMemory("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	g, err := d.CreateGame(t.Context(), "visits", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	w0 := knowledgeTestWorld()
	w0.RecordVisit(1, 0, w0.Systems[0], model.VisitSetup)
	w0.RecordVisit(2, 0, w0.Systems[1], model.VisitSetup)
	if err := d.SaveSetup(t.Context(), g.ID, w0); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(t.Context(), g.ID, 0); err != nil {
		t.Fatal(err)
	}
	return d, g
}

func visitedBy(w *model.World, sp, x, y, z int) bool {
	for _, s := range w.Systems {
		if s.X == x && s.Y == y && s.Z == z {
			return model.ContactBit(s.VisitedBy, sp-1)
		}
	}
	return false
}

func TestSystemVisitsRoundTrip(t *testing.T) {
	ctx := t.Context()
	d, g := visitGame(t)
	ws := d.WorldStore(g.ID, 1)

	// A new turn starts with the earlier turns' visits as VisitedBy bits and
	// no visit events of its own.
	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !visitedBy(w, 1, 1, 1, 1) || !visitedBy(w, 2, 5, 5, 5) || visitedBy(w, 1, 5, 5, 5) {
		t.Fatalf("turn 1 VisitedBy not derived from turn 0's visits")
	}
	if len(w.SystemVisits) != 0 {
		t.Fatalf("turn 1 starts with %d visit events, want 0", len(w.SystemVisits))
	}

	// A first visit is recorded; a second arrival records nothing.
	if !w.RecordVisit(1, 1, w.Systems[1], model.VisitJump) {
		t.Fatal("species 1's first visit to 5 5 5 was not recorded")
	}
	if w.RecordVisit(1, 1, w.Systems[1], model.VisitMove) || w.RecordVisit(1, 1, w.Systems[0], model.VisitJump) {
		t.Fatal("a repeat visit was recorded")
	}
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}

	// A later phase of the same turn keeps the turn's events.
	w, err = ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(w.SystemVisits) != 1 || w.SystemVisits[0].Source != model.VisitJump || !visitedBy(w, 1, 5, 5, 5) {
		t.Fatalf("turn 1 reloaded: events %+v, visited %v", w.SystemVisits, visitedBy(w, 1, 5, 5, 5))
	}
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatalf("saving the reloaded turn again: %v", err)
	}

	// Species reads are as of a turn and carry the first visit's turn.
	for _, tc := range []struct {
		turn int
		want string
	}{{0, "[1 1 1 @0 setup]"}, {1, "[1 1 1 @0 setup] [5 5 5 @1 jump]"}} {
		vs, err := d.SystemVisits(ctx, g.ID, 1, tc.turn)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, v := range vs {
			got = append(got, fmt.Sprintf("[%d %d %d @%d %s]", v.X, v.Y, v.Z, v.Turn, v.Source))
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("SystemVisits as of %d = %v, want %s", tc.turn, got, tc.want)
		}
	}
}

func TestSystemVisitsDiscardAndRelease(t *testing.T) {
	ctx := t.Context()
	d, g := visitGame(t)
	ws := d.WorldStore(g.ID, 1)
	w, err := ws.LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	w.RecordVisit(1, 1, w.Systems[1], model.VisitJump)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}

	// Discarding the candidate removes its visits and keeps turn 0's.
	if err := d.DiscardTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	if w, err = ws.LoadWorld(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if visitedBy(w, 1, 5, 5, 5) || len(w.SystemVisits) != 0 || !visitedBy(w, 1, 1, 1, 1) {
		t.Fatalf("after discard: visited 5 5 5 = %v, events %+v", visitedBy(w, 1, 5, 5, 5), w.SystemVisits)
	}

	// A rerun records the visit again, and release freezes it.
	w.RecordVisit(1, 1, w.Systems[1], model.VisitWormhole)
	if err := ws.IngestWorld(ctx, "", w); err != nil {
		t.Fatal(err)
	}
	if err := d.ReleaseTurn(ctx, g.ID, 1); err != nil {
		t.Fatal(err)
	}
	if err := ws.IngestWorld(ctx, "", w); err == nil {
		t.Fatal("wrote visits into released turn 1")
	}
	w2, err := d.WorldStore(g.ID, 2).LoadWorld(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !visitedBy(w2, 1, 5, 5, 5) || len(w2.SystemVisits) != 0 {
		t.Fatalf("turn 2: visited 5 5 5 = %v, events %+v", visitedBy(w2, 1, 5, 5, 5), w2.SystemVisits)
	}
	vs, err := d.SystemVisits(ctx, g.ID, 1, 2)
	if err != nil || len(vs) != 2 || vs[1].Source != model.VisitWormhole || vs[1].Turn != 1 {
		t.Fatalf("visits as of 2 = %+v, err %v", vs, err)
	}
}

// TestSystemVisitsRefuseUnrecorded checks that the store refuses a world
// whose VisitedBy bits and visit events disagree, so a visit the engine marks
// without World.RecordVisit cannot be lost silently.
func TestSystemVisitsRefuseUnrecorded(t *testing.T) {
	ctx := t.Context()
	d, g := visitGame(t)
	ws := d.WorldStore(g.ID, 1)
	for _, tc := range []struct {
		name   string
		change func(w *model.World)
		want   string
	}{
		{"bit without an event", func(w *model.World) { model.SetSpeciesBit(&w.Systems[1].VisitedBy, 1) }, "no visit event"},
		{"event without a bit", func(w *model.World) {
			w.SystemVisits = append(w.SystemVisits, model.SystemVisit{SpeciesID: 1, X: 5, Y: 5, Z: 5, Source: model.VisitJump})
		}, "bit is clear"},
		{"a second first visit", func(w *model.World) {
			w.SystemVisits = append(w.SystemVisits, model.SystemVisit{SpeciesID: 1, X: 1, Y: 1, Z: 1, Source: model.VisitJump})
		}, "write system visit"},
		{"a cleared bit", func(w *model.World) { w.Systems[0].VisitedBy = [model.NumContactWords]uint32{} }, "bit is clear"},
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
