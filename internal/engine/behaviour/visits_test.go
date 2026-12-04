package behaviour_test

import (
	"strconv"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

// TestSystemVisits checks the visit events (#19) in every game: setup
// records each species' home system, and during a turn a visit event appears
// only in the phase that moves ships or names colonies, once per species and
// system, for a system the species had not visited, dated to the turn.
func TestSystemVisits(t *testing.T) {
	sources := map[model.VisitSource]int{}
	for _, g := range allGames(t) {
		t.Run(g.Name, func(t *testing.T) {
			w0 := startWorld(t, g)
			for _, sp := range w0.Species {
				home := 0
				for _, v := range w0.SystemVisits {
					if v.SpeciesID == sp.ID && v.Source == model.VisitSetup && v.X == sp.X && v.Y == sp.Y && v.Z == sp.Z {
						home++
					}
				}
				if home != 1 {
					t.Errorf("SP %d has %d setup visits of its home system, want 1", sp.ID, home)
				}
			}

			play(t, g, func(s step) {
				added := s.after.SystemVisits[len(s.before.SystemVisits):]
				for i, v := range s.before.SystemVisits {
					if s.after.SystemVisits[i] != v {
						t.Errorf("%s: visit event %d changed from %+v to %+v", s, i, v, s.after.SystemVisits[i])
					}
				}
				allowed := map[string][]model.VisitSource{
					engine.PhaseJump:         {model.VisitJump, model.VisitMishap, model.VisitMove, model.VisitWormhole, model.VisitOrder},
					engine.PhasePreDeparture: {model.VisitColony},
				}[s.phase]
				for _, v := range added {
					sources[v.Source]++
					ok := false
					for _, src := range allowed {
						ok = ok || v.Source == src
					}
					if !ok {
						t.Errorf("%s: unexpected visit event %+v", s, v)
					}
					if v.Turn != s.turn {
						t.Errorf("%s: visit event %+v is dated turn %d", s, v, v.Turn)
					}
					sys := systemAt(s.before, strconv.Itoa(v.X), strconv.Itoa(v.Y), strconv.Itoa(v.Z))
					if sys == nil || model.ContactBit(sys.VisitedBy, v.SpeciesID-1) {
						t.Errorf("%s: visit event %+v for a system already visited or not a star", s, v)
					}
				}
			})
		})
	}
	t.Logf("visit events by source: %v", sources)
	for _, src := range []model.VisitSource{model.VisitJump, model.VisitOrder, model.VisitColony, model.VisitWormhole} {
		if sources[src] == 0 {
			t.Errorf("the games recorded no %q visits; want some", src)
		}
	}
}
