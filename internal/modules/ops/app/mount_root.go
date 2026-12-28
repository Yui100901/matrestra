package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// MountRoot resolves a read-only disk attribution for the host adapter. The
// browser cannot supply paths or inspect directories outside the file policy.
func (s *Service) MountRoot(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (string, error) {
	if err := s.Background(ctx, tx, a, "ops.file_read", scope(id)); err != nil {
		return "", err
	}
	settings, err := s.settings(ctx, tx, a, id)
	if err != nil {
		return "", err
	}
	root := settings.Policy.Root
	if root == "" {
		root = settings.BaseRoot
	}
	if !constraints.ValidRoot(root) {
		return "", access.ErrDenied
	}
	return root, nil
}
