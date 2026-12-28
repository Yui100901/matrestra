package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/protection"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const protect = "delivery.protect"

var protectionRecordID = regexp.MustCompile("^[A-Z2-7]{26}$")

type protectionScope struct{ Space, Project, Service string }
type protectionAccess struct {
	Source, Storage, Verify remote.Target
	Read, Restore           api.VaultUse
	ServiceRevision         int64
}
type protectionPolicy struct {
	Config api.ProtectionConfig
	Actor  access.Subject
	Access protectionAccess
}
type recoveryPoint struct {
	Copy    api.ProtectionCopy
	Archive protection.Archive
	Storage api.ProjectUse
	Binding api.SSHBinding
}
type protectionIntent struct {
	Job      api.ProtectionJob
	Scope    protectionScope
	Revision int64
	Actor    access.Subject
	Access   protectionAccess
	Original remote.Target
}

func (s *Service) protectionScope(ctx context.Context, tx *sql.Tx, a access.Subject, project, service string) (protectionScope, error) {
	key := protectionScope{a.Space, project, service}
	_, err := s.authorize(ctx, tx, a, project, protect)
	return key, err
}

func (k protectionScope) version(ctx context.Context, tx *sql.Tx) (int64, error) {
	var rev int64
	err := tx.QueryRowContext(ctx, `SELECT revision FROM delivery_services WHERE space_id=? AND project_id=? AND service=? AND removed=0`, k.Space, k.Project, k.Service).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, access.ErrConflict
	}
	return rev, err
}

func (k protectionScope) policy(ctx context.Context, tx *sql.Tx) (protectionPolicy, int64, bool, error) {
	var p protectionPolicy
	var raw []byte
	var next int64
	var stale bool
	err := tx.QueryRowContext(ctx, `SELECT snapshot,next_at,stale FROM delivery_protection WHERE space_id=? AND project_id=? AND service=?`, k.Space, k.Project, k.Service).Scan(&raw, &next, &stale)
	if errors.Is(err, sql.ErrNoRows) {
		return p, 0, false, nil
	}
	if err != nil {
		return p, 0, false, err
	}
	if json.Unmarshal(raw, &p) != nil || p.Config.ProjectID != k.Project || p.Config.Service != k.Service || p.Actor.Space != k.Space {
		return p, 0, false, access.ErrConflict
	}
	return p, next, stale, nil
}

func (k protectionScope) busy(ctx context.Context, tx *sql.Tx) (bool, error) {
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_protection_jobs WHERE space_id=? AND project_id=? AND service=? AND status IN ('queued','running'))`, k.Space, k.Project, k.Service).Scan(&active)
	return active, err
}

func (s *Service) databaseGrant(ctx context.Context, tx *sql.Tx, a access.Subject, d api.ProtectionDatabase, role string) (api.VaultUse, error) {
	if s.Vault == nil {
		return api.VaultUse{}, access.ErrDenied
	}
	return s.Vault.Resolve(ctx, tx, a, d.CredentialID, api.VaultUse{Purpose: "delivery", Kind: "job", Target: "pg." + d.Machine.Target + "." + role, Version: d.Version})
}

func (s *Service) protectionAccess(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ProtectionConfig) (protectionAccess, error) {
	var v protectionAccess
	k, err := s.protectionScope(ctx, tx, a, c.ProjectID, c.Service)
	if err != nil {
		return v, err
	}
	if v.ServiceRevision, err = k.version(ctx, tx); err != nil {
		return v, err
	}
	if v.Source, err = s.machine(ctx, tx, a, c.Source.Machine); err != nil {
		return v, err
	}
	if v.Storage, err = s.machine(ctx, tx, a, c.Storage); err != nil {
		return v, err
	}
	if v.Source.Binding.Trusted.Fingerprint == v.Storage.Binding.Trusted.Fingerprint {
		return v, access.ErrConflict
	}
	if v.Read, err = s.databaseGrant(ctx, tx, a, c.Source, "source"); err != nil {
		return v, err
	}
	if c.Verify != nil {
		if v.Verify, err = s.machine(ctx, tx, a, c.Verify.Machine); err != nil {
			return v, err
		}
		b := v.Verify.Binding
		if b.User == "root" || b.Trusted.Fingerprint == v.Source.Binding.Trusted.Fingerprint || b.Trusted.Fingerprint == v.Storage.Binding.Trusted.Fingerprint {
			return v, access.ErrConflict
		}
		if v.Restore, err = s.databaseGrant(ctx, tx, a, *c.Verify, "verify"); err != nil {
			return v, err
		}
	}
	return v, nil
}

func (s *Service) ProtectionSave(ctx context.Context, c api.ProtectionConfig) (api.ProtectionConfig, error) {
	err := s.Run(ctx, protect, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		now := s.Bus.Now()
		next, ok := protection.Next(c, now)
		if !ok {
			return access.ErrInvalid
		}
		grants, err := s.protectionAccess(ctx, tx, a, c)
		if err != nil {
			return err
		}
		key := protectionScope{a.Space, c.ProjectID, c.Service}
		before, _, _, err := key.policy(ctx, tx)
		if err != nil {
			return err
		}
		active, err := key.busy(ctx, tx)
		if err != nil {
			return err
		}
		if active || c.Revision != before.Config.Revision {
			return access.ErrConflict
		}
		c.Revision++
		snapshot, err := json.Marshal(protectionPolicy{c, a, grants})
		if err != nil {
			return err
		}
		var cleanup int64
		if c.AutoCleanup {
			cleanup = now.UnixMilli()
		}
		err = insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_protection(space_id,project_id,service,revision,snapshot,next_at,cleanup_at)
       VALUES(?,?,?,?,?,?,?) ON CONFLICT(space_id,project_id,service) DO UPDATE SET
       revision=excluded.revision,snapshot=excluded.snapshot,next_at=excluded.next_at,cleanup_at=excluded.cleanup_at,stale=0 WHERE revision=?`,
			a.Space, c.ProjectID, c.Service, c.Revision, snapshot, next, cleanup, c.Revision-1))
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.protection_save", c.ProjectID+"."+c.Service)
	})
	if err != nil {
		return api.ProtectionConfig{}, err
	}
	return c, nil
}

// Keep both the most recent backup and the most recently verified copy.
type retention struct {
	latest, verified string
	before           int64
}

func (k protectionScope) retention(ctx context.Context, tx *sql.Tx, c api.ProtectionConfig, now time.Time) (retention, error) {
	r := retention{before: now.AddDate(0, 0, -c.RetentionDays).UnixMilli()}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT id FROM delivery_protection_copies WHERE space_id=? AND project_id=? AND service=? AND status='available' ORDER BY created_at DESC,id DESC LIMIT 1),''),
 COALESCE((SELECT id FROM delivery_protection_copies WHERE space_id=? AND project_id=? AND service=? AND status='available' AND verified_at>0 ORDER BY verified_at DESC,id DESC LIMIT 1),'')`,
		k.Space, k.Project, k.Service, k.Space, k.Project, k.Service).Scan(&r.latest, &r.verified)
	return r, err
}

type protectionScanner interface{ Scan(...any) error }

func (r retention) read(row protectionScanner) (recoveryPoint, error) {
	var raw []byte
	var v recoveryPoint
	var status string
	var pinned bool
	var at int64
	if err := row.Scan(&raw, &status, &pinned, &at); err != nil {
		return v, err
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, err
	}
	c := &v.Copy
	c.Status, c.Pinned, c.LastVerifiedAt = status, pinned, at
	c.Removable = status == "available" && !pinned && r.latest != "" && c.ID != r.latest && c.ID != r.verified && c.CreatedAt <= r.before
	return v, nil
}

func (k protectionScope) point(ctx context.Context, tx *sql.Tx, id string, r retention) (recoveryPoint, error) {
	p, err := r.read(tx.QueryRowContext(ctx, `SELECT snapshot,status,pinned,verified_at FROM delivery_protection_copies WHERE space_id=? AND project_id=? AND service=? AND id=?`, k.Space, k.Project, k.Service, id))
	if errors.Is(err, sql.ErrNoRows) || err == nil && (p.Copy.ID != id || p.Copy.Status != "available") {
		return p, access.ErrConflict
	}
	return p, err
}

func (s *Service) ProtectionPin(ctx context.Context, in api.ProtectionPin) (api.ProtectionCopy, error) {
	var out api.ProtectionCopy
	err := s.Run(ctx, protect, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		k, err := s.protectionScope(ctx, tx, a, in.ProjectID, in.Service)
		if err != nil {
			return err
		}
		active, err := k.busy(ctx, tx)
		if err != nil {
			return err
		}
		if active {
			return access.ErrConflict
		}
		p, _, _, err := k.policy(ctx, tx)
		if err != nil {
			return err
		}
		r, err := k.retention(ctx, tx, p.Config, s.Bus.Now())
		if err != nil {
			return err
		}
		if _, err = k.point(ctx, tx, in.CopyID, r); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE delivery_protection_copies SET pinned=? WHERE id=?`, in.Pinned, in.CopyID); err != nil {
			return err
		}
		v, err := k.point(ctx, tx, in.CopyID, r)
		if err != nil {
			return err
		}
		out = v.Copy
		action := "delivery.protection_pin"
		if !in.Pinned {
			action = "delivery.protection_unpin"
		}
		return s.Audit(ctx, tx, a, action, in.CopyID)
	})
	return out, err
}

func (s *Service) ProtectionPage(ctx context.Context, in api.ProtectionQuery) (api.ProtectionPage, error) {
	out := api.ProtectionPage{Jobs: []api.ProtectionJob{}, Copies: []api.ProtectionCopy{}}
	err := s.Run(ctx, protect, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		k, err := s.protectionScope(ctx, tx, a, in.ProjectID, in.Service)
		if err != nil {
			return err
		}
		if in.JobOffset < 0 || in.CopyOffset < 0 || in.JobID != "" &&
			(in.JobOffset != 0 || in.CopyOffset != 0 || !protectionRecordID.MatchString(in.JobID)) {
			return access.ErrInvalid
		}
		rev, err := k.version(ctx, tx)
		if err != nil {
			return err
		}
		p, next, stale, err := k.policy(ctx, tx)
		if err != nil {
			return err
		}
		if in.JobID != "" {
			// A direct receipt does not need the policy, copies or any sibling
			// jobs. Match all three keys again under current service access.
			v, err := readIntent(tx.QueryRowContext(ctx, `SELECT snapshot,status,finished_at,reason
 FROM delivery_protection_jobs WHERE space_id=? AND project_id=? AND service=? AND id=?`, k.Space, k.Project, k.Service, in.JobID))
			if errors.Is(err, sql.ErrNoRows) {
				return access.ErrDenied
			}
			if err != nil {
				return err
			}
			if p.Config.Revision == 0 || v.Scope != k || v.Job.ID != in.JobID {
				return access.ErrDenied
			}
			out.Jobs, out.JobCount = []api.ProtectionJob{v.Job}, 1
			return nil
		}
		if p.Config.Revision == 0 {
			return nil
		}
		out.Config, out.NextAt, out.Stale = &p.Config, next, stale || p.Access.ServiceRevision != rev
		r, err := k.retention(ctx, tx, p.Config, s.Bus.Now())
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM delivery_protection_copies WHERE space_id=? AND project_id=? AND service=?),
    (SELECT COUNT(*) FROM delivery_protection_jobs WHERE space_id=? AND project_id=? AND service=?)`, k.Space, k.Project, k.Service, k.Space, k.Project, k.Service).Scan(&out.CopyCount, &out.JobCount)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot,status,pinned,verified_at FROM delivery_protection_copies WHERE space_id=? AND project_id=? AND service=? ORDER BY created_at DESC,id DESC LIMIT 10 OFFSET ?`, k.Space, k.Project, k.Service, in.CopyOffset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			point, err := r.read(rows)
			if err != nil {
				return err
			}
			out.Copies = append(out.Copies, point.Copy)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		jobs, err := tx.QueryContext(ctx, `SELECT snapshot,status,finished_at,reason FROM delivery_protection_jobs WHERE space_id=? AND project_id=? AND service=? ORDER BY created_at DESC,id DESC LIMIT 10 OFFSET ?`, k.Space, k.Project, k.Service, in.JobOffset)
		if err != nil {
			return err
		}
		defer jobs.Close()
		for jobs.Next() {
			v, err := readIntent(jobs)
			if err != nil {
				return err
			}
			out.Jobs = append(out.Jobs, v.Job)
		}
		return jobs.Err()
	})
	if err != nil {
		return api.ProtectionPage{}, err
	}
	return out, nil
}

func readIntent(row protectionScanner) (protectionIntent, error) {
	var raw []byte
	var v protectionIntent
	var status, reason string
	var at int64
	if err := row.Scan(&raw, &status, &at, &reason); err != nil {
		return v, err
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return v, err
	}
	v.Job.Status, v.Job.FinishedAt, v.Job.Reason = status, at, reason
	return v, nil
}
