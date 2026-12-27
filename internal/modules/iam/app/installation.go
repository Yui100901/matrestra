package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"maps"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	rootBuiltin = "installation_root"
	rootName    = "安装超级管理员"
)

// IsInstallationRoot checks the active, space-bound session. Installation-wide
// listener and broker changes must not be authorized by a space admin alone.
func (s *Service) IsInstallationRoot(ctx context.Context, tx *sql.Tx, actor access.Subject) (bool, error) {
	a, err := s.current(ctx, tx)
	if err != nil {
		return false, err
	}
	return a.member.InstallationRoot && a.subject() == actor, nil
}

func spaceIDs(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id FROM spaces ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var spaces []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		spaces = append(spaces, id)
	}
	return spaces, rows.Err()
}

// RootPending is only used by the local installer. Serving an old database
// must never add a privileged user, even if an environment variable is set.
func (s *Service) RootPending(ctx context.Context, explicit bool) (bool, error) {
	if frozen, err := s.bus.DB.Frozen(ctx); err != nil || frozen {
		return false, ErrClosed
	}
	var installed, initialized, manual bool
	err := s.bus.DB.Read().QueryRowContext(ctx, `SELECT root_principal IS NOT NULL,completed_at IS NOT NULL,code_mode
 FROM iam_setup WHERE singleton=1`).Scan(&installed, &initialized, &manual)
	if err != nil {
		return false, err
	}
	return !installed && (initialized && explicit || !initialized && !manual), nil
}

func newRoot() api.Member {
	return api.Member{ID: rand.Text(), Handle: "root", DisplayName: rootName, InstallationRoot: true}
}

// InstallRoot provisions a single new principal across all spaces, or none.
// A conflicting handle anywhere rolls back the entire operation. No existing
// member, even one called "root", can be adopted as the installation account.
func (s *Service) InstallRoot(ctx context.Context, password string, explicit bool) error {
	pending, err := s.RootPending(ctx, explicit)
	if err != nil {
		return err
	}
	if !pending {
		return ErrClosed
	}
	salt, hash, err := s.password(ctx, password)
	if err != nil {
		return err
	}
	return s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		pid := rand.Text()
		if _, err := tx.ExecContext(ctx, `INSERT INTO principals(id,kind,person_id,password_salt,password_hash,must_change)
 VALUES(?,'person',?,?,?,0)`, pid, pid, salt, hash); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE iam_setup SET root_principal=?, root_prompt=1, completed_at=coalesce(completed_at,?)
 WHERE singleton=1 AND root_principal IS NULL AND ((completed_at IS NULL AND code_mode=0) OR (completed_at IS NOT NULL AND ?))`,
			pid, s.bus.Now().UnixMilli(), explicit)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrClosed
		}
		spaces, err := spaceIDs(ctx, tx)
		if err != nil {
			return err
		}
		if len(spaces) == 0 {
			a := identity{principal: pid, person: pid, member: newRoot(), space: api.Space{ID: rand.Text(), Slug: "default", Name: "默认空间"}}
			if err := s.initializeSpace(ctx, tx, a, nil); err != nil {
				return err
			}
			return s.bus.Audit(ctx, tx, a.trace(a.space.ID), "setup.complete", "ok")
		}
		for _, space := range spaces {
			if err := s.syncRoot(ctx, tx, space); err != nil {
				return err
			}
		}
		return nil
	})
}

// Keep a real role, binding and delegation limits so object checks, previews,
// job revalidation and audit all see the same authority. Only this dedicated
// role follows the installed catalog. Ordinary grants stay version-pinned.
func (s *Service) syncRoot(ctx context.Context, tx *sql.Tx, space string) error {
	var root sql.NullString
	if err := tx.QueryRowContext(ctx, "SELECT root_principal FROM iam_setup WHERE singleton=1").Scan(&root); err != nil || !root.Valid {
		return err
	}
	a := identity{principal: "installer", member: api.Member{ID: "installer"}, space: api.Space{ID: space}}
	var member string
	err := tx.QueryRowContext(ctx, "SELECT id FROM memberships WHERE space_id=? AND principal_id=?", space, root.String).Scan(&member)
	if errors.Is(err, sql.ErrNoRows) {
		m := newRoot()
		if err := insertMember(ctx, tx, space, root.String, m); err != nil {
			return err
		}
		member = m.ID
	} else if err != nil {
		return err
	}

	r := api.Role{Name: rootName, Builtin: rootBuiltin, State: "active", Permissions: s.catalog.ids}
	action := "root.install"
	err = tx.QueryRowContext(ctx, "SELECT id,revision FROM roles WHERE space_id=? AND builtin=?", space, rootBuiltin).Scan(&r.ID, &r.Revision)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		r.ID, r.Revision = rand.Text(), 1
		res, err := tx.ExecContext(ctx, `INSERT INTO roles(id,space_id,builtin,name,state,revision)
 VALUES(?,?,?,?,'active',1) ON CONFLICT(space_id,name) DO NOTHING`, r.ID, space, rootBuiltin, rootName)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrConflict
		}
	case err != nil:
		return err
	default:
		stored, err := storedPoints(ctx, tx, r.ID, r.Revision)
		if err != nil {
			return err
		}
		current := make(map[string]int64, len(s.catalog.ids))
		for _, id := range s.catalog.ids {
			current[id] = s.catalog.byID[id].Version
		}
		if maps.Equal(stored, current) {
			return nil
		}
		var binding string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM role_bindings
 WHERE space_id=? AND role_id=? AND member_id=? AND revoked_at IS NULL`, space, r.ID, member).Scan(&binding); err != nil {
			return err
		}
		if err := s.retire(ctx, tx, a, binding); err != nil {
			return err
		}
		r.Revision++
		if _, err := tx.ExecContext(ctx, "UPDATE roles SET revision=? WHERE id=?", r.Revision, r.ID); err != nil {
			return err
		}
		action = "root.refresh"
	}
	if err := s.persistVersion(ctx, tx, a, r); err != nil {
		return err
	}
	if err := s.initialBinding(ctx, tx, a, member, r.ID, rootBuiltin); err != nil {
		return err
	}
	if err := bump(ctx, tx, space); err != nil {
		return err
	}
	return s.bus.Audit(ctx, tx, a.trace(member), action, "ok")
}
