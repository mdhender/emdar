package db

import (
	"context"
	"fmt"

	"github.com/mdhender/emdar/internal/model"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

const messageReceivedCols = `species_id, turn_no, seq, sender_id, sender_name, text`

// readMessagesReceived runs a query selecting messageReceivedCols and
// returns its rows as received messages.
func readMessagesReceived(conn *sqlite.Conn, ids speciesIDs, query string, args ...any) ([]model.MessageReceived, error) {
	var out []model.MessageReceived
	err := sqlitex.Execute(conn, query, &sqlitex.ExecOptions{
		Args: args,
		ResultFunc: func(stmt *sqlite.Stmt) error {
			sp, ok1 := ids.no[stmt.ColumnInt64(0)]
			sender, ok2 := ids.no[stmt.ColumnInt64(3)]
			if !ok1 || !ok2 {
				return fmt.Errorf("a received message names species rows %d and %d, which do not both have numbers",
					stmt.ColumnInt64(0), stmt.ColumnInt64(3))
			}
			out = append(out, model.MessageReceived{
				SpeciesID: sp, Turn: stmt.ColumnInt(1), Seq: stmt.ColumnInt(2),
				SenderID: sender, SenderName: stmt.ColumnText(4), Text: stmt.ColumnText(5),
			})
			return nil
		},
	})
	return out, err
}

// writeMessagesReceived writes w's received messages as turn's.
func writeMessagesReceived(conn *sqlite.Conn, game int64, turn int, w *model.World, ids speciesIDs) error {
	for _, m := range w.MessagesReceived {
		sp, ok1 := ids.id[m.SpeciesID]
		sender, ok2 := ids.id[m.SenderID]
		if !ok1 || !ok2 {
			return fmt.Errorf("received message %d names species %d and %d, which do not both have species rows",
				m.Seq, m.SpeciesID, m.SenderID)
		}
		if err := sqlitex.Execute(conn, `INSERT INTO knowledge_message_received (game_id, `+messageReceivedCols+`)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, &sqlitex.ExecOptions{Args: []any{
			game, sp, turn, m.Seq, sender, m.SenderName, m.Text,
		}}); err != nil {
			return fmt.Errorf("write received message %d: %w", m.Seq, err)
		}
	}
	return nil
}

// MessagesReceived returns the messages speciesNo received in turn turnNo
// (that turn only), in sequence order.
func (s *DB) MessagesReceived(ctx context.Context, gameID int64, speciesNo, turnNo int) ([]model.MessageReceived, error) {
	conn, err := s.pool.Take(ctx)
	if err != nil {
		return nil, err
	}
	defer s.pool.Put(conn)
	ids, err := readSpeciesIDs(conn, gameID)
	if err != nil {
		return nil, err
	}
	spID, ok := ids.id[speciesNo]
	if !ok {
		return nil, nil
	}
	return readMessagesReceived(conn, ids, `SELECT `+messageReceivedCols+` FROM knowledge_message_received
		WHERE game_id = ? AND species_id = ? AND turn_no = ? ORDER BY seq`, gameID, spID, turnNo)
}

// MessagesReceived returns the messages speciesNo received in turn turnNo.
func (ks *KnowledgeStore) MessagesReceived(ctx context.Context, speciesNo, turnNo int) ([]model.MessageReceived, error) {
	return ks.db.MessagesReceived(ctx, ks.game, speciesNo, turnNo)
}
