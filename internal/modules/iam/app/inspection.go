package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
)

// Read-only access is a separate grant. It does not make a user a role
// designer or give access to the management directory or mutation plans.
func (s *Service) AuthorizationView(ctx context.Context, in api.AuthorizationViewQuery) (api.Authorization, error) {
	point := ""
	switch in.Page {
	case "grants":
		point = "iam.grants_read"
	case "delegation":
		point = "iam.limits_read"
	case "effective":
		point = "iam.effective_read"
	default:
		return api.Authorization{}, ErrInvalid
	}
	var out api.Authorization
	err := s.run(ctx, "authorization.view", point, func(ctx context.Context, tx *sql.Tx, a identity) error {
		member := a.member.ID
		if err := s.authorize(ctx, tx, a, "iam.members"); err == nil {
			member = ""
		} else if !errors.Is(err, ErrDenied) {
			return err
		}
		out = api.Authorization{Revision: a.revision, Roles: []api.Role{}, Bindings: []api.Binding{},
			Groups: []api.GrantGroup{}, Limits: []api.Limit{}, Permissions: []api.AvailablePermission{}}
		var err error
		out.Targets, err = s.inspectionTargets(ctx, tx, a)
		if err != nil || in.Page == "effective" {
			return err
		}
		used := map[string]bool{}
		if in.Page == "grants" {
			out.Bindings, err = bindingsFor(ctx, tx, a.space.ID, "", member)
			if err != nil {
				return err
			}
			// Include only the definitions referenced by visible records.
			// A group ID must never result in reading its other members.
			seen := map[string]bool{}
			for _, b := range out.Bindings {
				if seen[b.RoleID] {
					continue
				}
				seen[b.RoleID] = true
				r, err := readRole(ctx, tx, a.space.ID, b.RoleID)
				if err != nil {
					return err
				}
				out.Roles = append(out.Roles, r)
				for _, id := range r.Permissions {
					used[id] = true
				}
			}
		} else {
			out.Limits, err = readLimits(ctx, tx, a.space.ID, member)
			if err != nil {
				return err
			}
			for _, l := range out.Limits {
				used[l.Permission] = true
			}
		}
		points, err := s.availablePermissions(ctx, tx, a)
		if err != nil {
			return err
		}
		out.Permissions = slices.DeleteFunc(points, func(p api.AvailablePermission) bool { return !used[p.ID] })
		for i := range out.Permissions {
			out.Permissions[i].Assignable = false
		}
		return nil
	})
	if err != nil {
		return api.Authorization{}, err
	}
	return out, nil
}

// A read-only inspector gets the same concrete objects and labels as their
// own capabilities page. Never enumerate another member's objects to build
// a filter or expose candidates from the delegation envelope.
func (s *Service) inspectionTargets(ctx context.Context, tx *sql.Tx, a identity) ([]api.PermissionTarget, error) {
	caps, err := s.capabilities(ctx, tx, a, nil, true)
	if err != nil {
		return nil, err
	}
	out := make([]api.PermissionTarget, 0, len(caps.Objects))
	for _, object := range caps.Objects {
		out = append(out, object.PermissionTarget)
	}
	return out, nil
}
