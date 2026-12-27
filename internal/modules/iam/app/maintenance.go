package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) RenameMember(ctx context.Context, in api.RenameMember) error {
	const action = "members.rename"
	return s.run(ctx, action, "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !name(in.DisplayName) || in.Previous == in.DisplayName {
			return ErrInvalid
		}
		var previous string
		var revision int64
		err := tx.QueryRowContext(ctx, `SELECT display_name,revision FROM memberships WHERE space_id=? AND id=?
 AND principal_id IS NOT (SELECT root_principal FROM iam_setup WHERE singleton=1)`, a.space.ID, in.ID).Scan(&previous, &revision)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil {
			return err
		}
		if revision != in.Revision || previous != in.Previous {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "UPDATE memberships SET display_name=? WHERE space_id=? AND id=?", in.DisplayName, a.space.ID, in.ID); err != nil {
			return err
		}
		if err := bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(in.ID), action, "ok")
	})
}

// Both administrative reads and session invalidation use this exact
// predicate. The caller supplies a space and member from the same account.
const adminBinding = `SELECT 1 FROM role_bindings b
 JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id JOIN binding_scopes c ON c.binding_id=b.id
 WHERE r.builtin IN ('space_admin','installation_root')
 AND r.state='active' AND b.revoked_at IS NULL AND b.starts_at<=? AND (b.ends_at=0 OR b.ends_at>?)
 AND c.project='*' AND c.environment='*' AND c.node='*' AND c.object_id='*'`

// Account recovery is reserved to the built-in space administrators. A
// delegated directory editor must not be able to impersonate another user.
func (s *Service) spaceAdministrator(ctx context.Context, tx *sql.Tx, space, member string) (bool, error) {
	var ok bool
	now := s.bus.Now().UnixMilli()
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(`+adminBinding+`
 AND b.space_id=? AND b.member_id=?)`, now, now, space, member).Scan(&ok)
	return ok, err
}

// The current platform permission does not confer any membership in
// another space. Resolve the principal again, without changing its session.
func (s *Service) managedSpace(ctx context.Context, tx *sql.Tx, a identity, id string) (api.Space, string, bool, error) {
	var space api.Space
	var member string
	err := tx.QueryRowContext(ctx, `SELECT z.id,z.name,z.slug,m.id FROM spaces z JOIN memberships m ON m.space_id=z.id
 WHERE z.id=? AND m.principal_id=? AND m.enabled=1`, id, a.principal).Scan(&space.ID, &space.Name, &space.Slug, &member)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Space{}, "", false, ErrDenied
	}
	if err != nil {
		return api.Space{}, "", false, err
	}
	canManage := id == a.space.ID
	if !canManage {
		canManage, err = s.spaceAdministrator(ctx, tx, id, member)
	}
	return space, member, canManage, err
}

func (s *Service) SpaceDetail(ctx context.Context, in api.SpaceDetailQuery) (api.SpaceDetail, error) {
	out := api.SpaceDetail{Members: []api.Member{}}
	err := s.run(ctx, "space.detail", "platform.spaces", func(ctx context.Context, tx *sql.Tx, a identity) error {
		space, member, manage, err := s.managedSpace(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		out.Space, out.CanRename = space, manage
		if !manage {
			return nil
		}
		// Show neither a roster nor a count without a directory grant on
		// both sides of the boundary. Check in this same transaction.
		if err := s.authorize(ctx, tx, a, "iam.members"); err != nil {
			if errors.Is(err, ErrDenied) {
				return nil
			}
			return err
		}
		if space.ID != a.space.ID {
			target, err := liveMember(ctx, tx, space.ID, member)
			if err != nil {
				return err
			}
			if err := s.authorize(ctx, tx, target, "iam.members"); err != nil {
				if errors.Is(err, ErrDenied) {
					return nil
				}
				return err
			}
		}
		out.CanListMembers = true
		out.Members, err = directoryMembers(ctx, tx, space.ID, nil)
		return err
	})
	if err != nil {
		return api.SpaceDetail{}, err
	}
	return out, nil
}

func (s *Service) RenameSpace(ctx context.Context, in api.RenameSpace) error {
	const action = "space.rename"
	return s.run(ctx, action, "platform.spaces", func(ctx context.Context, tx *sql.Tx, a identity) error {
		if !name(in.Name) || in.Name == in.Previous {
			return ErrInvalid
		}
		space, member, manage, err := s.managedSpace(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		if !manage {
			return ErrDenied
		}
		if space.Name != in.Previous {
			return ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "UPDATE spaces SET name=?,revision=revision+1 WHERE id=?", in.Name, in.ID); err != nil {
			return err
		}
		a.space.ID, a.member.ID = in.ID, member
		return s.bus.Audit(ctx, tx, a.trace(in.ID), action, "ok")
	})
}

const resetPassword = "members.password.reset"

// This predicate is shared with the member directory. Account credentials
// span memberships. Never reset a shared identity, an installation account,
// an administrator, a delegated grantor, an independent reviewer or a
// controlled operation's configurator. Include future bindings so a temporary password cannot inherit a reserved seat.
func (s *Service) recoverable(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (map[string]memberTarget, error) {
	admin, err := s.spaceAdministrator(ctx, tx, a.Space, a.Member)
	if err != nil || !admin {
		return nil, err
	}
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT m.id,p.id,p.epoch,m.revision FROM memberships m JOIN principals p ON p.id=m.principal_id
 WHERE m.space_id=? AND (?='' OR m.id=?) AND p.kind='person' AND m.enabled=1 AND p.enabled=1 AND p.id<>?
 AND p.id IS NOT (SELECT root_principal FROM iam_setup WHERE singleton=1)
 AND NOT EXISTS (SELECT 1 FROM memberships x WHERE x.principal_id=p.id AND x.space_id<>m.space_id)
 AND NOT EXISTS (SELECT 1 FROM role_bindings b JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 LEFT JOIN role_permissions rp ON rp.role_id=r.id AND rp.revision=r.revision
 WHERE b.space_id=m.space_id AND b.member_id=m.id AND b.revoked_at IS NULL AND (b.ends_at=0 OR b.ends_at>?)
 AND (r.builtin IN ('platform_admin','space_admin','installation_root') OR rp.permission LIKE 'iam.%'
 OR rp.permission IN ('platform.modules','platform.spaces') OR rp.permission LIKE '%.approve'
 OR rp.permission LIKE '%.review' OR rp.permission LIKE '%.configure' OR rp.permission LIKE '%.handover'))
 AND NOT EXISTS (SELECT 1 FROM delegation_limits l WHERE l.space_id=m.space_id AND l.member_id=m.id
 AND l.admin_binding IS NULL AND l.revoked_at IS NULL AND (l.ends_at=0 OR l.ends_at>?))`, a.Space, id, id, a.Principal, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]memberTarget{}
	for rows.Next() {
		var key string
		var m memberTarget
		if err := rows.Scan(&key, &m.principal, &m.epoch, &m.revision); err != nil {
			return nil, err
		}
		result[key] = m
	}
	return result, rows.Err()
}

type recovery struct {
	Change    api.MemberPassword
	Principal string
	Epoch     int64
}

func (s *Service) recoveryTarget(ctx context.Context, tx *sql.Tx, a access.Subject, id string, revision int64) (memberTarget, error) {
	if id == "" || revision < 1 {
		return memberTarget{}, ErrInvalid
	}
	targets, err := s.recoverable(ctx, tx, a, id)
	if err != nil {
		return memberTarget{}, err
	}
	m, ok := targets[id]
	if !ok {
		return memberTarget{}, ErrDenied
	}
	if m.revision != revision {
		return memberTarget{}, ErrConflict
	}
	return m, nil
}

func (s *Service) PreviewMemberPassword(ctx context.Context, in api.MemberPasswordTarget) error {
	return s.run(ctx, "members.password.preview", "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		_, err := s.recoveryTarget(ctx, tx, a.subject(), in.ID, in.Revision)
		return err
	})
}

func (s *Service) recovery(ctx context.Context, tx *sql.Tx, a access.Subject, in api.MemberPassword) (recovery, error) {
	if !validPassword(in.Temporary) {
		return recovery{}, ErrInvalid
	}
	m, err := s.recoveryTarget(ctx, tx, a, in.ID, in.Revision)
	if err != nil {
		return recovery{}, err
	}
	return recovery{Change: in, Principal: m.principal, Epoch: m.epoch}, nil
}

// Check the actual command before either password derivation. The
// preview is optional and an earlier success is never used as authority.
func (s *Service) checkRecovery(ctx context.Context, action string, change api.MemberPassword) error {
	return s.run(ctx, action, "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		_, err := s.recovery(ctx, tx, a.subject(), change)
		return err
	})
}

func (s *Service) ReviewMemberPassword(ctx context.Context, in api.MemberPasswordReview) (api.Ticket, error) {
	if err := s.checkRecovery(ctx, "members.password.review", in.Change); err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, resetPassword, "iam.members", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.recovery(ctx, tx, a, in.Change)
	})
}

func (s *Service) ApplyMemberPassword(ctx context.Context, in api.MemberPasswordApply) error {
	// Run Argon2 outside the writer, after checking access. Revalidate
	// the actor, the exact command and both identity revisions at commit.
	if err := s.checkRecovery(ctx, resetPassword, in.Change); err != nil {
		return err
	}
	salt, hash, err := s.password(ctx, in.Change.Temporary)
	if err != nil {
		return err
	}
	return s.run(ctx, resetPassword, "iam.members", func(ctx context.Context, tx *sql.Tx, a identity) error {
		cmd, err := s.recovery(ctx, tx, a.subject(), in.Change)
		if err != nil {
			return err
		}
		if err = s.Consume(ctx, tx, in.Token, resetPassword, cmd); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE principals SET password_salt=?,password_hash=?,must_change=1,epoch=epoch+1,
 temporary_until=?,temporary_used=0 WHERE id=?`, salt, hash, s.bus.Now().Add(24*time.Hour).UnixMilli(), cmd.Principal); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE memberships SET revision=revision+1 WHERE space_id=? AND id=?", a.space.ID, in.Change.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE member_id=?", in.Change.ID); err != nil {
			return err
		}
		if err = s.administrators(ctx, tx, a.space.ID); err != nil {
			return err
		}
		if err = bump(ctx, tx, a.space.ID); err != nil {
			return err
		}
		return s.bus.Audit(ctx, tx, a.trace(in.Change.ID), resetPassword, "ok")
	})
}
