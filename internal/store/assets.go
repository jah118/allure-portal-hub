package store

import (
	"context"
	"fmt"
)

// ReserveAsset records a shared asset's content hash. A later upload with different content fails with ErrConflict.
func (s *Store) ReserveAsset(ctx context.Context, path, hash string) error {
	if _, err := s.DB.ExecContext(ctx,
		`INSERT INTO assets(path,hash) VALUES(?,?) ON CONFLICT(path) DO NOTHING`, path, hash); err != nil {
		return err
	}
	var saved string
	if err := s.DB.QueryRowContext(ctx, `SELECT hash FROM assets WHERE path=?`, path).Scan(&saved); err != nil {
		return err
	}
	if saved != hash {
		return fmt.Errorf("%w: shared asset already has different content", ErrConflict)
	}
	return nil
}
