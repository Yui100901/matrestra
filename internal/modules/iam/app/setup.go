package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// IssueCode requires offline operator access to the data directory and master
// key. Reissuing immediately replaces any previous, still unused code.
func (s *Service) IssueCode(ctx context.Context) (string, error) {
	token := rand.Text()
	key := sha256.Sum256([]byte(token))
	if frozen, err := s.bus.DB.Frozen(ctx); err != nil || frozen {
		return "", ErrClosed
	}
	err := s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, "UPDATE iam_setup SET token_hash=?,valid_until=?,code_mode=1 WHERE singleton=1 AND completed_at IS NULL", key[:], s.bus.Now().Add(CodeLifetime).UnixMilli())
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n != 1 {
			return ErrClosed
		}
		return s.bus.Audit(ctx, tx, work.Trace{Space: "platform", Actor: "local", Subject: "operator", Target: "iam", Cause: rand.Text()}, "setup.issue", "ok")
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) Setup(ctx context.Context) (api.SetupStatus, error) {
	var out api.SetupStatus
	err := s.bus.DB.Read().QueryRowContext(ctx, "SELECT completed_at IS NOT NULL, token_hash IS NOT NULL AND valid_until>? FROM iam_setup WHERE singleton=1", s.bus.Now().UnixMilli()).Scan(&out.Initialized, &out.Ready)
	out.Choices = []string{}
	if out.Ready {
		out.Choices = []string{"audit_viewer"}
	}
	return out, err
}

func (s *Service) Bootstrap(ctx context.Context, in api.Bootstrap) error {
	// Require an explicit (possibly empty) selection. The grant list never
	// includes business permissions just because this is the first account.
	if !handle.MatchString(in.Space) || !name(in.Name) || !handle.MatchString(in.Handle) || !name(in.DisplayName) || in.Business == nil ||
		len(in.Business) > 1 || len(in.Business) == 1 && in.Business[0] != "audit_viewer" {
		return ErrInvalid
	}
	key := sha256.Sum256([]byte(in.Code))
	var one int
	if err := s.bus.DB.Read().QueryRowContext(ctx, "SELECT 1 FROM iam_setup WHERE singleton=1 AND completed_at IS NULL AND token_hash=? AND valid_until>?", key[:], s.bus.Now().UnixMilli()).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return s.reject(ctx, identity{}, "setup.complete", ErrClosed)
		}
		return err
	}
	salt, hash, err := s.password(ctx, in.Password)
	if err != nil {
		return err
	}
	err = s.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		now := s.bus.Now().UnixMilli()
		res, err := tx.ExecContext(ctx, `UPDATE iam_setup SET completed_at=?,token_hash=NULL,valid_until=0
    WHERE singleton=1 AND completed_at IS NULL AND token_hash=? AND valid_until>?`, now, key[:], now)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return ErrClosed
		}
		principal := rand.Text()
		if _, err = tx.ExecContext(ctx, `INSERT INTO principals(id,kind,person_id,password_salt,password_hash,must_change)
   VALUES(?,'person',?,?,?,0)`, principal, principal, salt, hash); err != nil {
			return err
		}
		a := identity{principal: principal, person: principal, member: api.Member{ID: rand.Text(), Handle: in.Handle, DisplayName: in.DisplayName},
			space: api.Space{ID: rand.Text(), Slug: in.Space, Name: in.Name}}
		grants := append([]string{"platform_admin", "space_admin"}, in.Business...)
		if err := s.initializeSpace(ctx, tx, a, grants); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(a.space.ID), "setup.complete", "ok")
	})
	return s.reject(ctx, identity{}, "setup.complete", err)
}

func (s *Service) initializeSpace(ctx context.Context, tx *sql.Tx, a identity, grants []string) error {
	space := a.space
	res, err := tx.ExecContext(ctx, "INSERT INTO spaces(id,slug,name) VALUES(?,?,?) ON CONFLICT(slug) DO NOTHING", space.ID, space.Slug, space.Name)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "UPDATE iam_setup SET primary_space=? WHERE singleton=1 AND primary_space IS NULL", space.ID); err != nil {
		return err
	}
	if err := insertMember(ctx, tx, a.space.ID, a.principal, a.member); err != nil {
		return err
	}
	if err := s.seed(ctx, tx, a); err != nil {
		return err
	}
	for _, code := range grants {
		var role string
		if err := tx.QueryRowContext(ctx, "SELECT id FROM roles WHERE space_id=? AND builtin=?", a.space.ID, code).Scan(&role); err != nil {
			return err
		}
		if err := s.initialBinding(ctx, tx, a, a.member.ID, role, code); err != nil {
			return err
		}
	}
	return s.syncRoot(ctx, tx, space.ID)
}

func (s *Service) initialBinding(ctx context.Context, tx *sql.Tx, a identity, member, role, code string) error {
	id := rand.Text()
	start := s.bus.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `INSERT INTO role_bindings(id,space_id,member_id,role_id,starts_at,granted_by)
   VALUES(?,?,?,?,?,?)`, id, a.space.ID, member, role, start, a.principal); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO binding_scopes VALUES(?,'*','*','*','*')", id); err != nil {
		return err
	}
	if err := s.adminLimits(ctx, tx, a, api.Binding{ID: id, Grant: api.Grant{MemberID: member, StartsAt: start}}, code); err != nil {
		return err
	}
	return s.bus.Audit(ctx, tx, a.trace(id), "binding.initial", "ok")
}

func (s *Service) CreateSpace(ctx context.Context, in api.CreateSpace) (api.Space, error) {
	var out api.Space
	err := s.run(ctx, "space.create", "platform.spaces", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !handle.MatchString(in.Slug) || !name(in.Name) {
			return ErrInvalid
		}
		out = api.Space{ID: rand.Text(), Slug: in.Slug, Name: in.Name}
		a.space = out
		a.member.ID = rand.Text()
		var grants []string
		if !a.member.InstallationRoot {
			grants = []string{"space_admin"}
		}
		if err := s.initializeSpace(ctx, tx, a, grants); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(out.ID), "space.create", "ok")
	})
	if err != nil {
		return api.Space{}, err
	}
	return out, nil
}
