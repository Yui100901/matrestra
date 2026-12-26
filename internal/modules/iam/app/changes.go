package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
)

type changePlan struct {
	input   api.ConfirmChange
	impact  api.ChangeImpact
	preview bool
}

func (s *Service) PreviewChange(ctx context.Context, in api.RoleChange) (api.ChangeImpact, error) {
	p := &changePlan{input: api.ConfirmChange{Change: in}, preview: true}
	if _, err := s.change(ctx, p); err != nil {
		return api.ChangeImpact{}, err
	}
	return p.impact, nil
}

func (s *Service) ApplyChange(ctx context.Context, in api.ConfirmChange) (api.ChangeReceipt, error) {
	if in.Token == "" || in.ExpiresAt <= 0 {
		return api.ChangeReceipt{}, ErrInvalid
	}
	return s.change(ctx, &changePlan{input: in})
}

// Only these local SQL commands may run under a preview savepoint.
// Neither external actions nor module commands can be passed by the caller.
func (s *Service) change(ctx context.Context, p *changePlan) (api.ChangeReceipt, error) {
	c := p.input.Change
	variants := []bool{c.Create != nil, c.Copy != nil, c.Update != nil, c.Grant != nil, c.Withdraw != nil, c.CreateGroup != nil, c.UpdateGroup != nil}
	n := 0
	for _, present := range variants {
		if present {
			n++
		}
	}
	if n != 1 || c.Revision < 1 {
		return api.ChangeReceipt{}, ErrInvalid
	}
	var r api.Role
	var b api.Binding
	var g api.GrantGroup
	var err error
	switch {
	case c.Create != nil:
		r, err = s.create(ctx, *c.Create, nil, p)
	case c.Copy != nil:
		r, err = s.create(ctx, api.RoleCreate{Name: c.Copy.Name}, c.Copy, p)
	case c.Update != nil:
		r, err = s.updateRole(ctx, *c.Update, p)
	case c.Grant != nil:
		b, err = s.assign(ctx, *c.Grant, p)
	case c.CreateGroup != nil:
		g, err = s.createGroup(ctx, *c.CreateGroup, p)
	case c.UpdateGroup != nil:
		g, err = s.updateGroup(ctx, *c.UpdateGroup, p)
	case c.Withdraw != nil:
		b.ID = c.Withdraw.ID
		err = s.withdraw(ctx, *c.Withdraw, p)
	}
	if err != nil || p.preview {
		return api.ChangeReceipt{}, err
	}
	return api.ChangeReceipt{RoleID: r.ID, BindingID: b.ID, GroupID: g.ID}, nil
}

func (s *Service) mutate(ctx context.Context, p *changePlan, action, permission string, do operation) error {
	if p == nil {
		return s.run(ctx, action, permission, do)
	}
	return s.run(ctx, action, permission, func(ctx context.Context, tx *sql.Tx, a identity) error {
		c := p.input.Change
		now := s.bus.Now()
		if c.Revision != a.revision || !p.preview && p.input.ExpiresAt <= now.UnixMilli() {
			return ErrConflict
		}
		out, err := s.describeChange(ctx, tx, a, c)
		if err != nil {
			return err
		}
		out.ExpiresAt = p.input.ExpiresAt
		if p.preview {
			out.ExpiresAt = now.Add(2 * time.Minute).UnixMilli()
		}
		// Reviews can change without bumping the membership revision. Sign the
		// complete freshly computed projection as well as the submitted command.
		mac := hmac.New(sha256.New, s.impactKey)
		if err := json.NewEncoder(mac).Encode([]any{a.version(), a.space.ID, c, out}); err != nil {
			return err
		}
		out.Token = base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
		if !p.preview {
			if !hmac.Equal([]byte(out.Token), []byte(p.input.Token)) {
				return ErrConflict
			}
			return do(ctx, tx, a)
		}
		// Exercise exactly the same validation as commit, including last-admin
		// and delegation invariants. None of the provisional rows or audit entries
		// survive preview. The outer writer also rolls back on any failure.
		if _, err := tx.ExecContext(ctx, "SAVEPOINT permission_preview"); err != nil {
			return err
		}
		if err := do(ctx, tx, a); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO permission_preview"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "RELEASE permission_preview"); err != nil {
			return err
		}
		p.impact = out
		return nil
	})
}

func (s *Service) describeChange(ctx context.Context, tx *sql.Tx, a identity, c api.RoleChange) (api.ChangeImpact, error) {
	out := api.ChangeImpact{Added: []string{}, Removed: []string{}, Members: []string{}, Affected: []string{}, Remaining: []string{}, Reviews: []api.ReviewRef{}}
	if c.Create != nil {
		out.Added = append(out.Added, c.Create.Permissions...)
		return out, nil
	}
	if c.Copy != nil {
		r, err := readRole(ctx, tx, a.space.ID, c.Copy.ID)
		out.Added = r.Permissions
		return out, err
	}
	bindings, err := readBindings(ctx, tx, a.space.ID, "")
	if err != nil {
		return out, err
	}
	members := map[string]bool{}
	var role string
	var group *api.GroupUpdate
	var replace, adding, removing bool
	switch {
	case c.CreateGroup != nil:
		role = c.CreateGroup.RoleID
		for _, member := range c.CreateGroup.MemberIDs {
			members[member] = true
		}
		adding = len(members) > 0
	case c.UpdateGroup != nil:
		group = c.UpdateGroup
		old, links, err := readGroup(ctx, tx, a.space.ID, group.ID)
		if err != nil {
			return out, err
		}
		role = old.RoleID
		replace = scopesChanged(old.Scopes, group.Scopes)
		for _, member := range group.MemberIDs {
			if replace || links[member] == "" {
				members[member] = true
				adding = true
			}
		}
		for member := range links {
			if replace || !slices.Contains(group.MemberIDs, member) {
				members[member] = true
				removing = true
			}
		}
	case c.Grant != nil:
		members[c.Grant.MemberID] = true
		role = c.Grant.RoleID
	case c.Update != nil:
		role = c.Update.ID
	case c.Withdraw != nil:
		for _, b := range bindings {
			if b.ID == c.Withdraw.ID {
				role = b.RoleID
				members[b.MemberID] = true
				break
			}
		}
	}
	old, err := readRole(ctx, tx, a.space.ID, role)
	if err != nil {
		return out, err
	}
	var before, after []string
	if (c.Update != nil || c.Withdraw != nil || removing) && old.State == "active" {
		before = old.Permissions
	}
	if c.Update != nil && c.Update.State == "active" {
		after = c.Update.Permissions
	}
	if c.Grant != nil || adding {
		after = old.Permissions
	}
	for _, id := range after {
		if !slices.Contains(before, id) {
			out.Added = append(out.Added, id)
		}
	}
	for _, id := range before {
		if !slices.Contains(after, id) {
			out.Removed = append(out.Removed, id)
		}
	}
	now := s.bus.Now().UnixMilli()
	for _, b := range bindings {
		if b.RoleID != role || b.Revoked || b.EndsAt != 0 && b.EndsAt <= now {
			continue
		}
		if c.Update != nil || c.Withdraw != nil && c.Withdraw.ID == b.ID ||
			group != nil && b.GroupID == group.ID && (replace || !slices.Contains(group.MemberIDs, b.MemberID)) {
			members[b.MemberID] = true
			out.Affected = append(out.Affected, b.ID)
		}
	}
	if len(members) > 0 {
		out.Members = slices.Sorted(maps.Keys(members))
		if err := s.authorize(ctx, tx, a, "iam.bindings"); err != nil {
			return out, err
		}
	}
	for _, b := range bindings {
		if !members[b.MemberID] || b.Revoked || b.EndsAt != 0 && b.EndsAt <= now || slices.Contains(out.Affected, b.ID) {
			continue
		}
		other, err := readRole(ctx, tx, a.space.ID, b.RoleID)
		if err != nil {
			return out, err
		}
		if other.State == "active" {
			out.Remaining = append(out.Remaining, b.ID)
		}
	}
	seen := map[string]bool{}
	for _, binding := range out.Affected {
		refs, err := s.reviewImpact(ctx, tx, a.space.ID, binding)
		if err != nil {
			return out, err
		}
		for _, ref := range refs {
			if !seen[ref.ID] {
				out.Reviews = append(out.Reviews, ref)
				seen[ref.ID] = true
			}
		}
	}
	return out, nil
}

// Projection through the owning provider avoids joining a module's tables.
// Only pending or approved reviews with a matching source are relevant.
func (s *Service) reviewImpact(ctx context.Context, tx *sql.Tx, space, binding string) ([]api.ReviewRef, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT x.operation_id,x.permission FROM iam_operation_sources x
 JOIN role_bindings b ON b.id=x.binding_id AND b.revision=x.binding_revision
 JOIN roles r ON r.id=b.role_id AND r.revision=x.role_revision
 WHERE x.space_id=? AND x.binding_id=? ORDER BY x.operation_id,x.permission`, space, binding)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []api.ReviewRef
	for rows.Next() {
		var id, point string
		if err := rows.Scan(&id, &point); err != nil {
			return nil, err
		}
		v := s.objects[owner(point)].Reviews
		if v == nil || point != v.Request && point != v.Approve && point != v.Execute {
			continue
		}
		on, err := s.enabled(ctx, tx, point)
		if err != nil {
			return nil, err
		}
		if !on {
			continue
		}
		d, err := v.Load(ctx, tx, space, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if d.Space != space || d.ID != id || d.Module != owner(point) {
			return nil, ErrDenied
		}
		if (d.State == "pending" || d.State == "approved") && s.bus.Now().UnixMilli() < d.ExpiresAt {
			refs = append(refs, d.ReviewRef)
		}
	}
	return refs, rows.Err()
}
