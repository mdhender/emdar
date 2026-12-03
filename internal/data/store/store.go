// Package store defines the persistence interface the game engine uses.
package store

import (
	"context"

	"github.com/mdhender/emdar/internal/model"
)

// Store is the interface the game engine uses to load and save a game's World.
type Store interface {
	// IngestWorld persists a complete game World, replacing any prior state for the bound turn.
	IngestWorld(ctx context.Context, gameID string, w *model.World) error
	// LoadWorld reads the complete game World back into memory.
	LoadWorld(ctx context.Context, gameID string) (*model.World, error)
	// Close releases any resources held by the store.
	Close() error
}
