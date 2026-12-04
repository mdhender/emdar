package engine

import "github.com/mdhender/emdar/internal/model"

// CloseTurn prepares a world in memory for its next turn (fh#78): it empties
// every species' event log, the interspecies transactions, and the knowledge
// events (scans, wormhole disclosures, first visits and contacts, alien
// sightings, telescope observations and notices, received messages), which all belong to the
// turn that has just been reported. The C engine left this to the
// gamemaster's cleanup script (bash/fhclean), which deleted the logs and
// interspecies.dat.
//
// internal/db keeps all of these with their turn, so a world loaded for a
// new turn already has none of them. Never save a world closed this way back
// into the turn it was loaded from: that would delete the turn's logs and
// events, and db refuses it once visits or contacts disagree with their
// events.
func CloseTurn(w *model.World) {
	for _, sp := range w.Species {
		sp.Log = nil
	}
	w.Transactions = nil
	w.SystemScans = nil
	w.WormholeDests = nil
	w.SystemVisits = nil
	w.SpeciesContacts = nil
	w.AlienColoniesSeen = nil
	w.AlienShipsSeen = nil
	w.TelescopeNotices = nil
	w.MessagesReceived = nil
}
