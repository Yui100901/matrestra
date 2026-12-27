package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
)

func insertMember(ctx context.Context, tx *sql.Tx, space, principal string, m api.Member) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO memberships(id,space_id,principal_id,handle,display_name)
 VALUES(?,?,?,?,?) ON CONFLICT(space_id,handle) DO NOTHING`, m.ID, space, principal, m.Handle, m.DisplayName)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return nil
}

// Only Members supplies the recovery map. Space details are read-only and
// must never advertise a password operation in a different session scope.
func directoryMembers(ctx context.Context, tx *sql.Tx, space string, eligible map[string]memberTarget) ([]api.Member, error) {
	list := []api.Member{}
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.handle,m.display_name,p.kind,m.enabled,m.revision,p.must_change,
   p.id IS (SELECT root_principal FROM iam_setup WHERE singleton=1)
   FROM memberships m JOIN principals p ON p.id=m.principal_id WHERE m.space_id=? ORDER BY m.handle`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m api.Member
		if err := rows.Scan(&m.ID, &m.Handle, &m.DisplayName, &m.Kind, &m.Enabled, &m.Revision, &m.PasswordChangeRequired, &m.InstallationRoot); err != nil {
			return nil, err
		}
		_, m.CanResetPassword = eligible[m.ID]
		list = append(list, m)
	}
	return list, rows.Err()
}

func (s *Service) Members(ctx context.Context) ([]api.Member, error) {
	var list []api.Member
	err := s.run(ctx, "members.read", "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		eligible, err := s.recoverable(ctx, tx, a.subject(), "")
		if err != nil {
			return err
		}
		list, err = directoryMembers(ctx, tx, a.space.ID, eligible)
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (s *Service) AddMember(ctx context.Context, in api.AddMember) (api.Member, error) {
	const action = "members.add"
	// Check authority before spending CPU on an initial password. Check it
	// again after hashing, in the same transaction as the actual write.
	if err := s.run(ctx, action, "iam.members", func(context.Context, *sql.Tx, identity) error { return nil }); err != nil {
		return api.Member{}, err
	}
	if !handle.MatchString(in.Handle) || !name(in.DisplayName) || !slices.Contains([]string{"person", "automation", "application", "device"}, in.Kind) {
		return api.Member{}, ErrInvalid
	}
	var salt, hash []byte
	var err error
	if in.Kind == "person" {
		salt, hash, err = s.password(ctx, in.InitialPassword)
		if err != nil {
			return api.Member{}, err
		}
	} else if in.InitialPassword != "" {
		return api.Member{}, ErrInvalid
	}
	m := api.Member{ID: rand.Text(), Handle: in.Handle, DisplayName: in.DisplayName, Kind: in.Kind, Enabled: true, Revision: 1, PasswordChangeRequired: in.Kind == "person"}
	err = s.run(ctx, action, "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		pid := rand.Text()
		owner := a.person
		if m.Kind == "person" {
			owner = pid
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO principals(id,kind,person_id,password_salt,password_hash,must_change)
    VALUES(?,?,?,?,?,?)`, pid, in.Kind, owner, salt, hash, m.Kind == "person"); err != nil {
			return err
		}
		if err := insertMember(ctx, tx, a.space.ID, pid, m); err != nil {
			return err
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(m.ID), action, "ok")
	})
	if err != nil {
		return api.Member{}, err
	}
	return m, nil
}

func (s *Service) UpdateMember(ctx context.Context, in api.UpdateMember) error {
	const action = "members.status"
	return s.run(ctx, action, "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		var principal string
		var revision int64
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT principal_id,revision,enabled FROM memberships WHERE space_id=? AND id=?
   AND principal_id IS NOT (SELECT root_principal FROM iam_setup WHERE singleton=1)`, a.space.ID, in.ID).Scan(&principal, &revision, &active)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if revision != in.Revision || active == in.Enabled {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "UPDATE memberships SET enabled=?,revision=revision+1 WHERE id=? AND space_id=?", in.Enabled, in.ID, a.space.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE principals SET enabled=EXISTS
   (SELECT 1 FROM memberships WHERE principal_id=? AND enabled=1) WHERE id=?`, principal, principal); err != nil {
			return err
		}
		if err := s.administrators(ctx, tx, a.space.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE member_id=?", in.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(in.ID), action, "ok")
	})
}
