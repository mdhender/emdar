package behaviour_test

import (
	"bytes"
	"testing"

	"github.com/mdhender/emdar/internal/engine"
	"github.com/mdhender/emdar/internal/model"
)

// TestAlienObservations checks the alien observation events (#21) in every
// game: sector sightings are recorded in finish, TELESCOPE results in
// post-arrival and telescope notices in finish, each dated to the turn and
// never to the observer itself; and a species' report has an "Aliens at"
// section exactly when it has sector sightings.
func TestAlienObservations(t *testing.T) {
	counts := map[string]int{}
	for _, g := range allGames(t) {
		t.Run(g.Name, func(t *testing.T) {
			play(t, g, func(s step) {
				nc, ns, nn := len(s.before.AlienColoniesSeen), len(s.before.AlienShipsSeen), len(s.before.TelescopeNotices)
				newCols, newShips, newNotices := s.after.AlienColoniesSeen[nc:], s.after.AlienShipsSeen[ns:], s.after.TelescopeNotices[nn:]
				check := func(kind string, src model.ObservationSource, turn, observer, alien int) {
					counts[kind+"/"+string(src)]++
					want := map[model.ObservationSource]string{model.ObservedInSector: engine.PhaseFinish, model.ObservedByTelescope: engine.PhasePostArrival}[src]
					if s.phase != want || turn != s.turn || observer == alien {
						t.Errorf("%s: %s observation from %q in phase %s, turn %d, of species %d by %d", s, kind, src, s.phase, turn, alien, observer)
					}
				}
				for _, c := range newCols {
					check("colony", c.Source, c.Turn, c.SpeciesID, c.AlienID)
				}
				for _, sh := range newShips {
					check("ship", sh.Source, sh.Turn, sh.SpeciesID, sh.AlienID)
				}
				for _, n := range newNotices {
					counts["notice"]++
					if s.phase != engine.PhaseFinish || n.Turn != s.turn {
						t.Errorf("%s: telescope notice %+v", s, n)
					}
				}
				if s.phase != engine.PhaseFinish {
					return
				}
				for _, sp := range s.after.Species {
					sighted := false
					for _, c := range s.after.AlienColoniesSeen {
						sighted = sighted || (c.SpeciesID == sp.ID && c.Source == model.ObservedInSector)
					}
					for _, sh := range s.after.AlienShipsSeen {
						sighted = sighted || (sh.SpeciesID == sp.ID && sh.Source == model.ObservedInSector)
					}
					report := engine.RenderReport(s.after, sp, engine.ReportOptions{})
					if bytes.Contains(report, []byte("\n\nAliens at x = ")) != sighted {
						t.Errorf("%s: SP %d has sightings %v but its report disagrees", s, sp.ID, sighted)
					}
				}
			})
		})
	}
	t.Logf("observations: %v", counts)
	for _, k := range []string{"colony/sector", "ship/sector", "colony/telescope", "ship/telescope", "notice"} {
		if counts[k] == 0 {
			t.Errorf("the games recorded no %s observations; want some", k)
		}
	}
}
