package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// Only a verified restoration of the previous instances is a rollback
// result. A refused Compose plan or lost acknowledgement cannot imply one.
func (s *Service) ProjectTaskResult(ctx context.Context, tx *sql.Tx, a access.Subject, v api.NotificationItem, provider string) (api.NotificationItem, string, error) {
	var empty api.NotificationItem
	o, err := load(ctx, tx, a.Space, v.Target)
	if err != nil {
		return empty, "", err
	}
	if o.Job != v.Target || o.RunID == "" || o.RunID != v.RunID || o.ProjectID != v.ProjectID ||
		o.Host.ProjectID != v.ProjectID || "containers."+o.Kind != provider {
		return empty, "", access.ErrDenied
	}
	p, err := s.read(ctx, tx, a, v.ProjectID)
	if err != nil {
		return empty, "", err
	}
	if p.Retired || p.ID != v.ProjectID {
		return empty, "", access.ErrDenied
	}
	if o.Kind == "dockerfile" && !s.canReadDockerfile(ctx, tx, a, o) {
		return empty, "", access.ErrDenied
	}
	live, _, err := s.bind(ctx, tx, a, o.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
	if err != nil {
		return empty, "", err
	}
	if live.Host.Engine != o.Host.Engine || live.Host.Fingerprint != o.Host.Fingerprint {
		return empty, "", access.ErrDenied
	}
	v.Name, v.Kind = sanitize.Redact(p.Name), o.State
	if v.Stage == "rollback" {
		if !restoredCompose(o) {
			return empty, "", access.ErrDenied
		}
		v.Kind = "restored"
	}
	return v, live.Grant, nil
}

func restoredCompose(o operation) bool {
	return o.Kind == "compose" && o.State == "failed" && o.Outcome == "restored_original" && len(o.ComposeInstances) > 0
}
