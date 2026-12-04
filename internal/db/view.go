package db

import (
	"context"

	"github.com/mdhender/emdar/internal/model"
)

// SpeciesView returns species speciesNo's own view of a game as of a turn
// (model.World.SpeciesView), or nil if it is not a species of the game. The
// world it projects from never leaves this package.
func (s *DB) SpeciesView(ctx context.Context, gameID int64, speciesNo, turnNo int) (*model.World, error) {
	w, err := s.WorldStore(gameID, turnNo).LoadWorld(ctx, "")
	if err != nil {
		return nil, err
	}
	return w.SpeciesView(speciesNo), nil
}

// SpeciesView returns species speciesNo's own view of the game as of a turn.
func (ks *KnowledgeStore) SpeciesView(ctx context.Context, speciesNo, turnNo int) (*model.World, error) {
	return ks.db.SpeciesView(ctx, ks.game, speciesNo, turnNo)
}
