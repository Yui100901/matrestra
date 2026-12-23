package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

// Group scopes are explicit, reviewed targets. Wildcards would let the
// underlying inventory silently expand a previously authorized group.
func validateSelection(in api.GroupSelection) error {
	if in.MemberIDs == nil || len(in.MemberIDs) > 100 || len(in.Scopes) == 0 || len(in.Scopes) > 100 || len(in.MemberIDs)*len(in.Scopes) > 1000 {
		return ErrInvalid
	}
	members := map[string]bool{}
	for _, id := range in.MemberIDs {
		if members[id] || !domain.Identifier(id) {
			return ErrInvalid
		}
		members[id] = true
	}
	scopes := map[api.Scope]bool{}
	for _, sc := range in.Scopes {
		if scopes[sc] || !domain.Valid(sc, false) {
			return ErrInvalid
		}
		scopes[sc] = true
	}
	return nil
}

func expands(old, next api.Role) bool {
	return next.State == "active" && (old.State != "active" || slices.ContainsFunc(next.Permissions, func(p string) bool { return !slices.Contains(old.Permissions, p) }))
}

// A group must not introduce administrative authority. Only targets that
// the installed object providers can resolve in this space are eligible.
func (s *Service) groupTargets(ctx context.Context, tx *sql.Tx, space string, r api.Role, scopes []api.Scope) error {
	if len(r.Permissions) == 0 {
		return ErrInvalid
	}
	checked := map[string]bool{}
	for _, point := range r.Permissions {
		id := owner(point)
		p, ok := s.objects[id]
		if !ok || s.catalog.byID[point].Scope != "object" {
			return ErrDenied
		}
		if checked[id] {
			continue
		}
		items, err := resolveObjects(ctx, tx, p, space)
		if err != nil {
			return err
		}
		for _, sc := range scopes {
			found := false
			for _, item := range items {
				if item.Scope == sc {
					found = true
					break
				}
			}
			if !found {
				return ErrDenied
			}
		}
		checked[id] = true
	}
	return nil
}

func (s *Service) groupOwner(ctx context.Context, tx *sql.Tx, space, ownerID string, r api.Role, in api.Grant) (identity, error) {
	issuer, err := liveMember(ctx, tx, space, ownerID)
	if err != nil {
		return identity{}, err
	}
	if err := s.authorize(ctx, tx, issuer, "iam.bindings"); err != nil {
		return identity{}, err
	}
	if err := s.coversGrant(ctx, tx, issuer, r, in); err != nil {
		return identity{}, err
	}
	return issuer, nil
}

// Editing or reactivating a referenced role is another form of expansion.
// Check the original delegator even if a stronger editor is making the change.
func (s *Service) checkGroupRevision(ctx context.Context, tx *sql.Tx, a identity, b api.Binding, next api.Role) error {
	var id string
	if err := tx.QueryRowContext(ctx, "SELECT owner_id FROM iam_grant_groups WHERE id=? AND space_id=?", b.GroupID, a.space.ID).Scan(&id); err != nil {
		return err
	}
	if _, err := s.groupOwner(ctx, tx, a.space.ID, id, next, b.Grant); err != nil {
		return err
	}
	return s.groupTargets(ctx, tx, a.space.ID, next, b.Scopes)
}
