package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

// HostCheck matches builder/destination but only inspects local, authorized
// configuration. Neither the result nor a cached panel grants future use.
func (s *Service) HostCheck(ctx context.Context, v api.ProjectUse) (api.DeliveryHostCheck, error) {
	var out api.DeliveryHostCheck
	err := s.Run(ctx, "delivery.host_check", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, v.ProjectID, ""); err != nil {
			return err
		}
		scope := projects.Scope(v.ProjectID)
		build := s.Demand(ctx, tx, "delivery.configure", scope) == nil
		deploy := s.Demand(ctx, tx, "delivery.targets", scope) == nil && s.Demand(ctx, tx, "delivery.artifacts", scope) == nil
		if !build && !deploy {
			return access.ErrDenied
		}
		if v.Purpose != "AUTOMATE" || v.Field != "summary" || v.Target == "" || v.Reference == "" {
			return access.ErrInvalid
		}
		reason := func(why string, err error) error {
			if err != nil && !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) && !errors.Is(err, access.ErrInvalid) {
				return err
			}
			if build {
				out.Build = why
			}
			if deploy {
				out.Deploy = why
			}
			return nil
		}
		if s.Use == nil || s.Freeze == nil || s.Connect == nil {
			return reason("offline", nil)
		}
		if err := s.Use(ctx, tx, a, v); err != nil {
			return reason("reference", err)
		}
		t, err := s.Freeze(ctx, tx, a, v.Target)
		if err != nil {
			return reason("ssh", err)
		}
		allowed, policy, err := hostpolicy.Resolve(ctx, tx, s.installedRoles(), a.Space, v.Target, t.Binding.Trusted.Fingerprint, t.Binding.User)
		if err != nil {
			return reason("changed", err)
		}
		if build {
			switch {
			case t.Binding.User == "root":
				out.Build = "root"
			case allowed:
				out.Build = "ready"
			case policy.Stage == "production":
				out.Build = "production"
			default:
				out.Build = "disabled"
			}
		}
		if deploy {
			out.Deploy = policy.Stage
			if out.Deploy == "" {
				out.Deploy = "disabled"
			}
		}
		return nil
	})
	return out, err
}
