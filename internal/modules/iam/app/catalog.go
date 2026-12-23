package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

var duties = map[string]string{
	"platform_admin": "平台管理员", "space_admin": "空间管理员", "project_admin": "项目管理员",
	"developer": "开发人员", "test_deployer": "测试部署员", "publisher": "生产发布员", "approver": "生产审批员",
	"monitor": "监控值守员", "device_operator": "设备操作员", "license_operator": "许可运营员", "audit_viewer": "审计查看员",
}

type catalog struct {
	byID     map[string]api.Permission
	ids      []string
	defaults map[string][]string
}

func compile(defs []module.Definition) (catalog, error) {
	c := catalog{byID: map[string]api.Permission{}, defaults: map[string][]string{}}
	for _, d := range defs {
		for _, p := range d.Permissions {
			if c.byID[p.ID].ID != "" {
				return c, ErrInvalid
			}
			c.byID[p.ID] = p
			c.ids = append(c.ids, p.ID)
			for _, code := range p.Duties {
				if duties[code] == "" || slices.Contains(c.defaults[code], p.ID) {
					return c, ErrInvalid
				}
				if (code == "platform_admin" || code == "space_admin") && d.ID != "platform" && d.ID != "iam" {
					return c, ErrInvalid
				}
				c.defaults[code] = append(c.defaults[code], p.ID)
			}
		}
	}
	for _, ids := range c.defaults {
		slices.Sort(ids)
		if !c.complete(ids) {
			return c, ErrInvalid
		}
	}
	for _, code := range []string{"space_admin", "platform_admin", "audit_viewer"} {
		if len(c.defaults[code]) == 0 {
			return c, ErrInvalid
		}
	}
	slices.Sort(c.ids)
	return c, nil
}

func (c catalog) complete(ids []string) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		p, ok := c.byID[id]
		if !ok || seen[id] {
			return false
		}
		seen[id] = true
		for _, dep := range p.Requires {
			if !slices.Contains(ids, dep) {
				return false
			}
		}
	}
	return true
}

func owner(permission string) string {
	id, _, _ := strings.Cut(permission, ".")
	return id
}

func (s *Service) enabled(ctx context.Context, tx *sql.Tx, permission string) (bool, error) {
	if s.catalog.byID[permission].ID == "" || s.bus.Gate == nil {
		return false, nil
	}
	err := s.bus.Gate(ctx, tx, owner(permission))
	if errors.Is(err, work.ErrUnavailable) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) persistVersion(ctx context.Context, tx *sql.Tx, a identity, r api.Role) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO role_versions VALUES(?,?,?,?,?,?)", r.ID, r.Revision, r.Name, r.State, a.principal, s.bus.Now().UnixMilli()); err != nil {
		return err
	}
	for _, perm := range r.Permissions {
		if _, err := tx.ExecContext(ctx, "INSERT INTO role_permissions VALUES(?,?,?,?)", r.ID, r.Revision, perm, s.catalog.byID[perm].Version); err != nil {
			return err
		}
	}
	return nil
}

// Seed new definitions only. Existing roles keep exactly the same permission
// versions after a package upgrade, including built-in roles.
func (s *Service) seed(ctx context.Context, tx *sql.Tx, a identity) error {
	for code, ids := range s.catalog.defaults {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM roles WHERE space_id=? AND builtin=?", a.space.ID, code).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			continue
		}
		r := api.Role{ID: rand.Text(), Name: duties[code], State: "active", Revision: 1, Builtin: code, Permissions: ids}
		if _, err := tx.ExecContext(ctx, "INSERT INTO roles(id,space_id,builtin,name,state,revision) VALUES(?,?,?,?,'active',1)", r.ID, a.space.ID, code, r.Name); err != nil {
			return err
		}
		if err := s.persistVersion(ctx, tx, a, r); err != nil {
			return err
		}
		if err := s.bus.Audit(ctx, tx, a.trace(r.ID), "role.seed", "ok"); err != nil {
			return err
		}
	}
	return nil
}

// Prepare is called before the first listener accepts traffic. The migration
// queues existing administrators exactly once for explicit delegation limits.
func (s *Service) Prepare(ctx context.Context) error {
	return s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT id FROM spaces")
		if err != nil {
			return err
		}
		defer rows.Close()
		var spaces []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			spaces = append(spaces, id)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range spaces {
			a := identity{principal: "installer", space: api.Space{ID: id}, member: api.Member{ID: "installer"}}
			if err := s.seed(ctx, tx, a); err != nil {
				return err
			}
		}
		pending, err := tx.QueryContext(ctx, `SELECT b.id,b.space_id,b.member_id,r.builtin,b.starts_at,b.ends_at
    FROM iam_initial_limits i JOIN role_bindings b ON b.id=i.binding_id JOIN roles r ON r.id=b.role_id`)
		if err != nil {
			return err
		}
		defer pending.Close()
		for pending.Next() {
			var b api.Binding
			var space, code string
			if err := pending.Scan(&b.ID, &space, &b.MemberID, &code, &b.StartsAt, &b.EndsAt); err != nil {
				return err
			}
			a := identity{principal: "installer", space: api.Space{ID: space}, member: api.Member{ID: "installer"}}
			if err := s.adminLimits(ctx, tx, a, b, code); err != nil {
				return err
			}
			if err := bump(ctx, tx, space); err != nil {
				return err
			}
		}
		if err := pending.Err(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM iam_initial_limits")
		return err
	})
}
