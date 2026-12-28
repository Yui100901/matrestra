package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// CheckFanout checks the selected pins inside the engine transaction. A
// template author must be able to build and deploy. A later rule publisher
// consumes the upstream output and must be able to run the child, without
// borrowing the author's Git lock or server credentials.
func (s *Service) CheckFanout(ctx context.Context, tx *sql.Tx, a access.Subject, v api.FanoutSpec, child api.GraphRef) (string, error) {
	project, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.artifacts")
	if err != nil {
		return "", err
	}
	id, rev, ok := domain.Version(v.Profile)
	if !ok {
		return "", access.ErrInvalid
	}
	p, err := currentProfile(ctx, tx, a.Space, id)
	if err != nil || p.Definition.ProjectID != v.ProjectID || p.Definition.Revision != rev {
		return "", access.ErrConflict
	}
	// Only a fingerprint leaves this adapter. Actual settings and credentials
	// are resolved again by the ordinary run-time authorizers.
	stamps := []any{project.Revision}
	if child.ID == "" {
		if _, err = s.authorize(ctx, tx, a, v.ProjectID, "delivery.build"); err != nil {
			return "", err
		}
		builder, err := s.builder(ctx, tx, a, p.Definition.Machine)
		if err != nil {
			return "", err
		}
		if builder.Binding != p.Binding {
			return "", access.ErrConflict
		}
		vars, err := s.environment(ctx, tx, a, p.Definition.Machine)
		if err != nil {
			return "", err
		}
		stamps = append(stamps, builder.Reference, vars.stamp)
		if v.LockID != "" {
			source, err := s.workspace(ctx, tx, a, v.ProjectID, v.LockID)
			if err != nil {
				return "", err
			}
			stamps = append(stamps, source.Meta.Digest)
		} else if v.Repository {
			repos, _, err := sources(ctx, tx, a.Space, v.ProjectID)
			if err != nil {
				return "", err
			}
			if len(repos.Items) == 0 {
				return "", access.ErrConflict
			}
			admitted, err := s.admit(ctx, tx, a, api.RepoRef{ProjectID: v.ProjectID, Revision: repos.Revision})
			if err != nil {
				return "", err
			}
			stamps = append(stamps, admitted.Sources, admitted.Uses)
		}
	}
	services, err := projectServices(ctx, tx, a.Space, v.ProjectID)
	if err != nil {
		return "", err
	}
	registered := map[string]api.ProjectService{}
	for _, service := range services {
		registered[service.Service] = service
	}
	used := map[string]bool{}
	for _, route := range v.Routes {
		if !slices.Contains(p.Definition.Products, route.Product) {
			return "", access.ErrConflict
		}
		var first api.DeployTarget
		for i, pin := range route.Targets {
			id, rev, ok := domain.Version(pin)
			if !ok {
				return "", access.ErrInvalid
			}
			target, machine, err := s.VerifiedTarget(ctx, tx, a, v.ProjectID, id, rev, child)
			if err != nil {
				return "", err
			}
			point := "delivery.deploy"
			if target.Stage == "production" && target.Probe {
				point = "delivery.execute"
			} else if target.Stage != "test" {
				return "", access.ErrDenied
			}
			if _, err = s.authorize(ctx, tx, a, v.ProjectID, point); err != nil {
				return "", err
			}
			service := registered[target.Service]
			if len(service.Products) > 0 && !slices.Contains(service.Products, route.Product.Name) {
				return "", access.ErrConflict
			}
			physical := domain.Physical(target)
			if used[physical] {
				return "", access.ErrInvalid
			}
			used[physical] = true
			if i == 0 {
				first = target
			} else if target.Service != first.Service || target.Stage != first.Stage || target.Machine.Environment != first.Machine.Environment {
				return "", access.ErrInvalid
			}
			vars, err := s.environment(ctx, tx, a, target.Machine)
			if err != nil {
				return "", err
			}
			stamps = append(stamps, service.Revision, physical, machine.Reference, vars.stamp)
		}
	}
	data, err := json.Marshal(stamps)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
