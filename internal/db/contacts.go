package db

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// loadContacts derives Species.Contact from the game's contact events up to
// and including turn, and loads turn's own events into w.SpeciesContacts so
// that a later phase of the turn keeps them.
func loadContacts(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) error {
	return sqlitex.Execute(conn, `SELECT species_id, contact_id, turn_no, seq, source
		FROM knowledge_species_contact WHERE game_id = ? AND turn_no <= ? ORDER BY turn_no, seq`, &sqlitex.ExecOptions{
		Args: []any{game, turn},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			spNo, ok1 := ids.no[stmt.ColumnInt64(0)]
			otherNo, ok2 := ids.no[stmt.ColumnInt64(1)]
			sp := w.SpeciesByNumber(spNo)
			if !ok1 || !ok2 || sp == nil || w.SpeciesByNumber(otherNo) == nil {
				return fmt.Errorf("a contact names species rows %d and %d, which are not both species of the game",
					stmt.ColumnInt64(0), stmt.ColumnInt64(1))
			}
			model.SetSpeciesBit(&sp.Contact, otherNo)
			if stmt.ColumnInt(2) == turn {
				w.SpeciesContacts = append(w.SpeciesContacts, model.SpeciesContact{
					SpeciesID: spNo, ContactID: otherNo, Turn: turn, Seq: stmt.ColumnInt(3),
					Source: model.ContactSource(stmt.ColumnText(4)),
				})
			}
			return nil
		},
	})
}

// writeContacts writes turn's contact events from w.SpeciesContacts, then
// checks that every Species.Contact bit in w is explained by a contact event
// of turn or an earlier one, and that every such event has its bit. A bit set
// without World.RecordContact is an engine bug that would be lost on the
// next load, so it is refused.
func writeContacts(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) error {
	for seq, c := range w.SpeciesContacts {
		id, ok1 := ids.id[c.SpeciesID]
		other, ok2 := ids.id[c.ContactID]
		if !ok1 || !ok2 {
			return fmt.Errorf("contact %d names species %d and %d, which do not both have species rows", seq, c.SpeciesID, c.ContactID)
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_species_contact
			(game_id, species_id, contact_id, turn_no, seq, source) VALUES (?, ?, ?, ?, ?, ?)`,
			&sqlitex.ExecOptions{Args: []any{game, id, other, turn, seq, string(c.Source)}}); err != nil {
			return fmt.Errorf("write contact %d (species %d met %d): %w", seq, c.SpeciesID, c.ContactID, err)
		}
	}

	type pair struct{ sp, other int }
	recorded := map[pair]bool{}
	err := sqlitex.Execute(conn, `SELECT species_id, contact_id FROM knowledge_species_contact WHERE game_id = ? AND turn_no <= ?`,
		&sqlitex.ExecOptions{
			Args: []any{game, turn},
			ResultFunc: func(stmt *sqlite.Stmt) error {
				recorded[pair{ids.no[stmt.ColumnInt64(0)], ids.no[stmt.ColumnInt64(1)]}] = true
				return nil
			},
		})
	if err != nil {
		return err
	}
	for _, sp := range w.Species {
		for _, other := range w.Species {
			p := pair{sp.ID, other.ID}
			switch set := model.ContactBit(sp.Contact, other.ID-1); {
			case set && !recorded[p]:
				return fmt.Errorf("species %d has met species %d with no contact event: set Contact with World.RecordContact", sp.ID, other.ID)
			case !set && recorded[p]:
				return fmt.Errorf("species %d has a contact event for species %d but its Contact bit is clear", sp.ID, other.ID)
			}
			delete(recorded, p)
		}
	}
	for p := range recorded {
		return fmt.Errorf("a contact event of species %d names species %d, which is not in the world being saved", p.sp, p.other)
	}
	return nil
}

// SpeciesContacts returns the species speciesNo has met with turn_no <=
// turnNo, each with the turn they first met and its name, ordered by the
// other species' number.
func (s *DB) SpeciesContacts(ctx context.Context, gameID int64, speciesNo, turnNo int) ([]model.SpeciesContact, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)

	spID, ok, err := speciesRowID(conn, gameID, speciesNo)
	if err != nil || !ok {
		return nil, err
	}
	var out []model.SpeciesContact
	// The met species' name is fixed at setup, so its row as of the turn
	// read gives the name it was met under.
	err = sqlitex.Execute(conn, `SELECT o.species_no, c.turn_no, c.seq, c.source,
		       (SELECT ws.name FROM world_species ws
		        WHERE ws.game_id = c.game_id AND ws.species_id = c.contact_id AND ws.turn_no <= ?3
		        ORDER BY ws.turn_no DESC LIMIT 1)
		FROM knowledge_species_contact c JOIN species o ON o.game_id = c.game_id AND o.id = c.contact_id
		WHERE c.game_id = ?1 AND c.species_id = ?2 AND c.turn_no <= ?3 ORDER BY o.species_no`, &sqlitex.ExecOptions{
		Args: []any{gameID, spID, turnNo},
		ResultFunc: func(stmt *sqlite.Stmt) error {
			out = append(out, model.SpeciesContact{
				SpeciesID: speciesNo, ContactID: stmt.ColumnInt(0),
				Turn: stmt.ColumnInt(1), Seq: stmt.ColumnInt(2), Source: model.ContactSource(stmt.ColumnText(3)),
				ContactName: stmt.ColumnText(4),
			})
			return nil
		},
	})
	return out, err
}

// SpeciesContacts returns the species speciesNo has met with turn_no <=
// turnNo, each with the turn they first met and its name.
func (ks *KnowledgeStore) SpeciesContacts(ctx context.Context, speciesNo, turnNo int) ([]model.SpeciesContact, error) {
	return ks.db.SpeciesContacts(ctx, ks.game, speciesNo, turnNo)
}
