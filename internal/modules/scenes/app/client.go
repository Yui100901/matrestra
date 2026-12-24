package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// A renewed token for the same live grant may inspect a past result. It
// never replaces the original session that authorizes queued actions.
func (r *invocation) belongs(c contract.Client) bool {
	prior := r.Caller.Client
	return r.View.Source == "APP" && c.Space == r.Space && r.View.AppID == c.AppID && r.View.Subject == c.Subject &&
		prior.AppID == c.AppID && prior.Subject == c.Subject && c.GrantID != "" && prior.GrantID == c.GrantID && prior.Stamp == c.Stamp
}

// AppResult refreshes existing receipts only. Project the root before it
// leaves the module. No child instance or private graph belongs to the client.
func (s *Service) AppResult(ctx context.Context, tx *sql.Tx, c contract.Client, id string) (api.SceneInvocation, error) {
	var zero api.SceneInvocation
	r, err := loadRun(ctx, tx, c.Space, id)
	if err != nil {
		return zero, err
	}
	if !r.belongs(c) || s.CheckClient == nil {
		return zero, access.ErrDenied
	}
	root := r.View.Calls[0]
	o, err := loadOperation(ctx, tx, c.Space, root.Operation)
	if err != nil {
		return zero, err
	}
	if err := s.CheckClient(ctx, tx, c, o.View); err != nil {
		return zero, err
	}
	if err := s.refresh(ctx, tx, &r); err != nil {
		return zero, err
	}
	r.View.Calls = r.View.Calls[:1:1]
	return r.View, nil
}
