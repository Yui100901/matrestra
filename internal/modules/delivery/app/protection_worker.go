package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/protection"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/ssh"
)

func (s *Service) registerProtection(w *work.Worker) {
	w.Handlers[work.Route{Module: "delivery", Name: "protect"}] = s.protectJob
	w.Handlers[work.Route{Module: "delivery", Name: "protect_tick"}] = s.protectTick
	w.Timers = append(w.Timers, work.Schedule{ID: "delivery.protect", Spec: work.Spec{Module: "delivery", Kind: "protect_tick", Recovery: work.Retry}, Every: 30 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
		var due bool
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return false, maskErr
		}
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_protection WHERE instr(?, '|'||space_id||'|')=0 AND ((next_at>0 AND next_at<=?) OR (cleanup_at>0 AND cleanup_at<=?)))`, stopped, now.UnixMilli(), now.UnixMilli()).Scan(&due)
		return due, err
	}})
}

func (s *Service) ProtectionStart(ctx context.Context, in api.ProtectionCommand) (api.ProtectionJob, error) {
	var v api.ProtectionJob
	err := s.Run(ctx, protect, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.RequestID == "" || in.Revision < 1 {
			return access.ErrInvalid
		}
		key, err := s.protectionScope(ctx, tx, a, in.ProjectID, in.Service)
		if err != nil {
			return err
		}
		p, _, _, err := key.policy(ctx, tx)
		if err != nil {
			return err
		}
		if p.Config.Revision != in.Revision {
			return access.ErrConflict
		}
		id, err := access.CreationID(a, protect, in.RequestID)
		if err != nil {
			return err
		}
		v, err = s.queueProtection(ctx, tx, p, a, in.Kind, "manual", id, in.CopyID)
		return err
	})
	if err != nil {
		return api.ProtectionJob{}, err
	}
	return v, nil
}

func (s *Service) queueProtection(ctx context.Context, tx *sql.Tx, p protectionPolicy, a access.Subject, kind, trigger, id, copyID string) (api.ProtectionJob, error) {
	c := p.Config
	k := protectionScope{a.Space, c.ProjectID, c.Service}
	now := s.Bus.Now()
	job := api.ProtectionJob{Kind: kind, ID: id, CopyID: copyID, Trigger: trigger, Status: "queued", CreatedAt: now.UnixMilli()}
	switch kind {
	case "backup":
		if copyID != "" {
			return job, access.ErrInvalid
		}
		job.CopyID = id
	case "verify":
		if c.Verify == nil || copyID == "" {
			return job, access.ErrInvalid
		}
		job.VerificationDB = "mx_verify_" + strings.ToLower(id)
	case "cleanup":
		if copyID == "" {
			return job, access.ErrInvalid
		}
	default:
		return job, access.ErrInvalid
	}
	active, err := k.busy(ctx, tx)
	if err != nil {
		return job, err
	}
	var duplicate bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_protection_jobs WHERE id=?)`, id).Scan(&duplicate); err != nil {
		return job, err
	}
	if active || duplicate {
		return job, access.ErrConflict
	}
	v := protectionIntent{Job: job, Scope: k, Revision: c.Revision, Actor: a}
	if _, err = s.freezeProtection(ctx, tx, p, &v); err != nil {
		return job, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return job, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO delivery_protection_jobs(space_id,project_id,service,id,created_at,snapshot,status) VALUES(?,?,?,?,?,?,'queued')`, k.Space, k.Project, k.Service, id, job.CreatedAt, raw); err != nil {
		return job, err
	}
	_, err = s.Bus.Enqueue(ctx, tx, a.Trace(id), work.Spec{Module: "delivery", Kind: "protect", Recovery: work.Retry}, now)
	if err != nil {
		return job, err
	}
	return job, s.Audit(ctx, tx, a, "delivery.protection_"+kind, id)
}

// Re-resolve the acting member's own references. A saved plan's credentials
// and the original storage binding never confer access to a different member.
func (s *Service) freezeProtection(ctx context.Context, tx *sql.Tx, p protectionPolicy, v *protectionIntent) (recoveryPoint, error) {
	var point recoveryPoint
	c := p.Config
	if c.Revision != v.Revision {
		return point, access.ErrConflict
	}
	fresh, err := s.protectionAccess(ctx, tx, v.Actor, c)
	if err != nil {
		return point, err
	}
	have := p.Access
	if fresh.ServiceRevision != have.ServiceRevision || fresh.Source.Binding != have.Source.Binding || fresh.Storage.Binding != have.Storage.Binding ||
		fresh.Verify.Binding != have.Verify.Binding || v.Job.Trigger == "schedule" && (fresh != have || p.Actor != v.Actor) {
		return point, access.ErrConflict
	}
	v.Access = fresh
	if v.Job.Kind == "backup" {
		return point, nil
	}
	rules, err := v.Scope.retention(ctx, tx, c, s.Bus.Now())
	if err != nil {
		return point, err
	}
	point, err = v.Scope.point(ctx, tx, v.Job.CopyID, rules)
	if err != nil {
		return point, err
	}
	if v.Job.Kind == "cleanup" && !point.Copy.Removable {
		return point, access.ErrConflict
	}
	if point.Storage.ProjectID != c.ProjectID {
		return point, access.ErrConflict
	}
	v.Original, err = s.machine(ctx, tx, v.Actor, point.Storage)
	if err != nil {
		return point, err
	}
	if v.Original.Binding != point.Binding {
		return point, access.ErrConflict
	}
	return point, nil
}

func (s *Service) protectTick(_ context.Context, _ work.Job) (work.Command, error) {
	return func(ctx context.Context, tx *sql.Tx) error {
		now := s.Bus.Now()
		var k protectionScope
		var next, cleanup int64
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return maskErr
		}
		err := tx.QueryRowContext(ctx, `SELECT space_id,project_id,service,next_at,cleanup_at FROM delivery_protection WHERE instr(?, '|'||space_id||'|')=0 AND ((next_at>0 AND next_at<=?) OR (cleanup_at>0 AND cleanup_at<=?))
       ORDER BY CASE WHEN next_at>0 AND (cleanup_at=0 OR next_at<=cleanup_at) THEN next_at ELSE cleanup_at END LIMIT 1`, stopped, now.UnixMilli(), now.UnixMilli()).Scan(&k.Space, &k.Project, &k.Service, &next, &cleanup)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		p, _, _, err := k.policy(ctx, tx)
		if err != nil {
			return err
		}
		c := p.Config
		active, err := k.busy(ctx, tx)
		if err != nil {
			return err
		}
		kind, copyID := "backup", ""
		var ok = true
		if next > 0 && next <= now.UnixMilli() {
			next, ok = protection.Next(c, now)
		} else {
			kind = "cleanup"
			cleanup = now.Add(time.Hour).UnixMilli()
			rules, err := k.retention(ctx, tx, c, now)
			if err != nil {
				return err
			}
			err = tx.QueryRowContext(ctx, `SELECT id FROM delivery_protection_copies WHERE space_id=? AND project_id=? AND service=?
         AND status='available' AND pinned=0 AND created_at<=? AND id NOT IN (?,?) ORDER BY created_at,id LIMIT 1`, k.Space, k.Project, k.Service, rules.before, rules.latest, rules.verified).Scan(&copyID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if copyID != "" || active {
				cleanup = now.Add(time.Minute).UnixMilli()
			}
		}
		if ok && !active && (kind == "backup" || copyID != "") {
			_, err = s.queueProtection(ctx, tx, p, p.Actor, kind, "schedule", rand.Text(), copyID)
			if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
				ok = false
			} else if err != nil {
				return err
			}
		}
		if !ok {
			next, cleanup = 0, 0
			if err = s.Audit(ctx, tx, p.Actor, "delivery.protection_paused", k.Project+"."+k.Service); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE delivery_protection SET next_at=?,cleanup_at=?,stale=? WHERE space_id=? AND project_id=? AND service=?`, next, cleanup, !ok, k.Space, k.Project, k.Service)
		return err
	}, nil
}

func (s *Service) protectJob(ctx context.Context, j work.Job) (work.Command, error) {
	var v protectionIntent
	var config api.ProtectionConfig
	var copy recoveryPoint
	var result protection.Archive
	reason := ""
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
			return err
		}
		policy, _, _, err := v.Scope.policy(ctx, tx)
		if err != nil {
			return err
		}
		check := v
		snapshot, err := s.freezeProtection(ctx, tx, policy, &check)
		if err != nil {
			return err
		}
		if check != v {
			return access.ErrConflict
		}
		config = policy.Config
		copy = snapshot
		return nil
	}
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		item, err := readIntent(tx.QueryRowContext(ctx, `SELECT snapshot,status,finished_at,reason FROM delivery_protection_jobs WHERE space_id=? AND id=?`, j.Space, j.Target))
		if err != nil {
			return err
		}
		v = item
		if v.Actor.Principal != j.Actor || v.Actor.Member != j.Subject || v.Scope.Space != j.Space || v.Actor.Space != j.Space || v.Job.ID != j.Target {
			return work.ErrRejected
		}
		// A recovered worker never sends an external operation a second time.
		if v.Job.Status != "queued" {
			reason = "interrupted"
			return nil
		}
		if err = guard(ctx, tx); err != nil {
			reason = "stale"
			return nil
		}
		_, err = tx.ExecContext(ctx, `UPDATE delivery_protection_jobs SET status='running' WHERE id=?`, j.Target)
		return err
	})
	if err != nil {
		return nil, err
	}
	if reason == "" {
		result, err = s.sendProtection(ctx, guard, v, config, copy)
		if err != nil {
			reason = protection.Reason(err)
		}
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		now := s.Bus.Now().UnixMilli()
		status, outcome := "succeeded", "ok"
		if reason == "" && guard(ctx, tx) != nil {
			reason = "interrupted"
		}
		if reason != "" {
			outcome, status = "failed", "failed"
			if reason == "interrupted" || reason == "cleanup" {
				status = "review"
			}
			if status == "review" && v.Job.Kind == "cleanup" {
				if _, err := tx.ExecContext(ctx, `UPDATE delivery_protection_copies SET status='review' WHERE id=?`, v.Job.CopyID); err != nil {
					return err
				}
			}
		} else {
			if err := storeProtection(ctx, tx, v, config, result, now); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE delivery_protection_jobs SET status=?,reason=?,finished_at=? WHERE id=?`, status, reason, now, j.Target)
		if err != nil {
			return err
		}
		if v.Job.Trigger == "schedule" && s.NotifyProtection != nil {
			if err := s.NotifyProtection(ctx, tx, j.Space, v.Scope.Project, "delivery.protection", v.Job.ID); err != nil {
				return err
			}
		}
		return s.Bus.Audit(ctx, tx, j.Trace, "delivery.protection_"+v.Job.Kind, outcome)
	}, nil
}

func (s *Service) sendProtection(ctx context.Context, guard func(context.Context, *sql.Tx) error, v protectionIntent, c api.ProtectionConfig, copy recoveryPoint) (protection.Archive, error) {
	var out protection.Archive
	t := protection.Transfer{Config: c, JobID: v.Job.ID, CopyID: v.Job.CopyID, Archive: copy.Archive, Guard: func() error { return s.Bus.DB.Write(ctx, guard) }}
	storage := v.Access.Storage
	if v.Job.Kind != "backup" {
		storage = v.Original
		t.Config.Directory = path.Dir(copy.Copy.Path)
	}
	run := func() error {
		var err error
		out, err = t.Run(v.Job.Kind)
		return err
	}
	err := s.Connect(ctx, v.Actor, storage, guard, func(client *ssh.Client) error {
		t.Storage = protection.SSH(client)
		if v.Job.Kind == "cleanup" {
			return run()
		}
		return s.Connect(ctx, v.Actor, v.Access.Source, guard, func(client *ssh.Client) error {
			t.Source = protection.SSH(client)
			return s.Vault.WithConsumer(ctx, v.Actor, c.Source.CredentialID, v.Access.Read, guard, func(secret []byte) error {
				t.SourceSecret = secret
				if v.Job.Kind == "backup" {
					return run()
				}
				return s.Connect(ctx, v.Actor, v.Access.Verify, guard, func(client *ssh.Client) error {
					t.Verify = protection.SSH(client)
					return s.Vault.WithConsumer(ctx, v.Actor, c.Verify.CredentialID, v.Access.Restore, guard, func(password []byte) error {
						t.VerifySecret = password
						return run()
					})
				})
			})
		})
	})
	return out, err
}

func storeProtection(ctx context.Context, tx *sql.Tx, v protectionIntent, c api.ProtectionConfig, a protection.Archive, now int64) error {
	switch v.Job.Kind {
	case "backup":
		point := recoveryPoint{Archive: a, Storage: c.Storage, Binding: v.Access.Storage.Binding, Copy: api.ProtectionCopy{ID: v.Job.CopyID, CreatedAt: now,
			SourceID: c.Source.Machine.Target, Database: c.Source.Database, StorageID: c.Storage.Target, Path: path.Join(c.Directory, "mx-"+v.Job.CopyID+".dump"), SHA256: a.Digest, Size: a.Size}}
		raw, err := json.Marshal(point)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_protection_copies(space_id,project_id,service,id,created_at,snapshot,status) VALUES(?,?,?,?,?,?,'available')`, v.Scope.Space, v.Scope.Project, v.Scope.Service, v.Job.CopyID, now, raw)
		return err
	case "verify":
		return insertedRevision(tx.ExecContext(ctx, `UPDATE delivery_protection_copies SET verified_at=? WHERE id=? AND status='available'`, now, v.Job.CopyID))
	case "cleanup":
		return insertedRevision(tx.ExecContext(ctx, `UPDATE delivery_protection_copies SET status='deleted' WHERE id=? AND status='available' AND pinned=0`, v.Job.CopyID))
	}
	return access.ErrInvalid
}
