package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"

	"github.com/Yui100901/matrestra/api"
)

func (s *Service) Me(ctx context.Context) (api.Account, error) {
	var out api.Account
	err := s.view(ctx, "account.read", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		out = api.Account{Scoped: []string{}, Member: a.member, Space: a.space, MustChange: a.mustChange, ExpiresAt: a.expiry, Revision: a.revision, Spaces: []api.Space{}, Permissions: []string{}}
		if a.mustChange {
			return nil
		}
		state, _, err := s.bus.SpaceState(ctx, tx, a.space.ID)
		if err != nil {
			return err
		}
		out.SpaceState = state
		// The session's internal row ID rotates on sign-in and space change,
		// including a switch back to the original membership. Use a separate
		// display namespace. The client never supplies it as authority.
		view := sha256.Sum256([]byte("matrestra/tab-view/" + a.session))
		out.ViewKey = hex.EncodeToString(view[:16])
		out.PasswordChangeRecommended = a.rootPrompt
		permissions, err := s.permissions(ctx, tx, a)
		if err != nil {
			return err
		}
		out.Permissions = permissions
		// Navigation hints for object-only duties. Never interpret these as
		// whole-space rights, and never replace a concrete target check.
		for _, id := range s.catalog.ids {
			if s.catalog.byID[id].Scope != "object" || !s.objects[owner(id)].ScopeOnly {
				continue
			}
			if _, err := s.grantsForObject(ctx, tx, a, id); err == nil {
				out.Scoped = append(out.Scoped, id)
			} else if !errors.Is(err, ErrDenied) {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, `SELECT z.id,z.slug,z.name FROM spaces z JOIN memberships m ON m.space_id=z.id
    WHERE m.principal_id=? AND m.enabled=1 ORDER BY z.slug`, a.principal)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item api.Space
			if err := rows.Scan(&item.ID, &item.Slug, &item.Name); err != nil {
				return err
			}
			out.Spaces = append(out.Spaces, item)
		}
		return rows.Err()
	})
	if err != nil {
		return api.Account{}, err
	}
	return out, nil
}

func (s *Service) Switch(ctx context.Context, in api.SwitchSpace) (string, error) {
	var token string
	const action = "account.switch"
	err := s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var target string
		err := tx.QueryRowContext(ctx, "SELECT id FROM memberships WHERE space_id=? AND principal_id=? AND enabled=1", in.ID, a.principal).Scan(&target)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", a.session); err != nil {
			return err
		}
		token, err = s.issue(ctx, tx, target, a.epoch, a.expiry)
		if err != nil {
			return err
		}
		// Do not expose the destination ID to the source space's audit readers.
		a.space.ID = in.ID
		a.member.ID = target
		return s.bus.Audit(ctx, tx, a.trace(target), action, "ok")
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) Logout(ctx context.Context) error {
	const action = "account.logout"
	return s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", a.session); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), action, "ok")
	})
}

func (s *Service) Sessions(ctx context.Context) ([]api.ActiveSession, error) {
	list := []api.ActiveSession{}
	err := s.view(ctx, "account.sessions", "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		rows, err := tx.QueryContext(ctx, `SELECT id,created_at,expires_at,id=?,marker,client_system,client_browser FROM sessions WHERE member_id=? AND epoch=?
   AND expires_at>? ORDER BY created_at DESC,id`, a.session, a.member.ID, a.epoch, s.bus.Now().UnixMilli())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row api.ActiveSession
			if err := rows.Scan(&row.ID, &row.CreatedAt, &row.ExpiresAt, &row.Current, &row.Marker, &row.System, &row.Browser); err != nil {
				return err
			}
			list = append(list, row)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (s *Service) Revoke(ctx context.Context, in api.RevokeSession) error {
	const action = "account.revoke"
	return s.run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a identity) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE member_id=? AND id=? AND id<>? AND epoch=? AND expires_at>?`,
			a.member.ID, in.ID, a.session, a.epoch, s.bus.Now().UnixMilli())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrDenied
		}
		return s.bus.Audit(ctx, tx, a.trace(a.member.ID), action, "ok")
	})
}
