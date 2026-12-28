package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// InspectionGroup resolves a whole group for either the current member or
// the original schedule owner. Missing visibility never narrows membership.
func (s *Service) InspectionGroup(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.NodeGroup, error) {
	if s.BackgroundSpace(ctx, tx, a, "nodes.groups") != nil && s.BackgroundSpace(ctx, tx, a, "nodes.approve") != nil {
		return api.NodeGroup{}, access.ErrDenied
	}
	return group(ctx, tx, a.Space, id, func(scope api.Scope) bool {
		return s.Background(ctx, tx, a, "nodes.read", scope) == nil
	})
}
