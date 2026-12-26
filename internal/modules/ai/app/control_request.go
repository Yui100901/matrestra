package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) controlSession(ctx context.Context, tx *sql.Tx, t api.ControlTarget) (string, error) {
	raw, err := s.StreamStamp(ctx, tx, objectChecks(t, true)...)
	if err != nil {
		return "", err
	}
	return fingerprint([]byte(raw))
}

// Re-resolve the full pinned decision from the provider, never a caller's
// description of a graph, server, host key, command or credential.
func (s *Service) controlBasis(ctx context.Context, tx *sql.Tx, a access.Subject, p api.ControlPolicy) (controlEvidence, error) {
	var e controlEvidence
	if !validPolicy(p) || !p.Enabled || p.Revision < 1 {
		return e, access.ErrInvalid
	}
	if p.MemberID != a.Member || p.MemberRevision != a.MemberRevision {
		return e, access.ErrDenied
	}
	old, err := readControlPolicy(ctx, tx, a.Space, p)
	if errors.Is(err, sql.ErrNoRows) {
		return e, access.ErrDenied
	}
	if err != nil {
		return e, err
	}
	if old.Policy != p || !separate(old.Manager, a) {
		return e, access.ErrConflict
	}
	fresh, err := s.bindPolicy(ctx, tx, old.Manager, p)
	if err != nil {
		return e, err
	}
	if fresh != old {
		return e, access.ErrConflict
	}
	stamp, err := s.controlStamp(ctx, tx, a, p.Target, request)
	if err != nil {
		return e, err
	}
	driver, err := s.provider(ctx, tx, p.Target.Tool)
	if err != nil {
		return e, err
	}
	impact, proof, err := driver.PreviewControlled(ctx, tx, a, p.Target, true)
	if err != nil {
		return e, err
	}
	if proof == "" || impact.Name != fresh.Impact.Name {
		return e, access.ErrConflict
	}
	basis, err := fingerprint([]any{fresh, a, stamp, impact, proof})
	return controlEvidence{Owner: a, Manager: fresh.Manager, Policy: p, Impact: impact, Basis: basis}, err
}

func (s *Service) auditControl(ctx context.Context, tx *sql.Tx, a access.Subject, p api.ControlPolicy, id, state string) error {
	trace := a.Trace(p.Target.ID)
	trace.Cause = id
	return s.Bus.Audit(ctx, tx, trace, "ai.control."+p.Target.Tool+"."+state, "ok")
}

func (s *Service) ControlRequest(ctx context.Context, in api.ControlRequest) (api.ControlRecord, error) {
	var out api.ControlRecord
	err := s.Run(ctx, "ai.control.propose", request, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p := in.Policy
		if !nonce.MatchString(in.Key) || !validPolicy(p) {
			return access.ErrInvalid
		}
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM ai_controls WHERE space_id=? AND member_id=? AND request_key=?`, a.Space, a.Member, in.Key).Scan(&id)
		if err == nil {
			r, err := s.visibleControl(ctx, tx, a, id)
			if err != nil {
				return err
			}
			if !r.Own || r.Policy != p {
				return access.ErrConflict
			}
			out = r.ControlRecord
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		e, err := s.controlBasis(ctx, tx, a, p)
		if err != nil {
			return err
		}
		e.Session, err = s.controlSession(ctx, tx, p.Target)
		if err != nil {
			return err
		}
		now := s.Bus.Now()
		e.CreatedAt = now.UnixMilli()
		var blocked bool
		// A new key must not evade an unresolved operation, including a
		// previous result still awaiting reconciliation after revocation.
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_controls
 WHERE space_id=? AND member_id=? AND tool=? AND target=? AND option=?
 AND ((state IN ('pending','approved') AND expires_at>?) OR
 (state='admitted' AND result NOT IN ('success','failed','blocked','timeout','partial'))))`,
			a.Space, a.Member, p.Target.Tool, p.Target.ID, p.Target.Option, e.CreatedAt).Scan(&blocked)
		if err != nil {
			return err
		}
		if blocked {
			return access.ErrConflict
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		id = rand.Text()
		_, err = tx.ExecContext(ctx, `INSERT INTO ai_controls(id,space_id,tool,member_id,target,option,request_key,revision,state,expires_at,updated_at,snapshot)
 VALUES(?,?,?,?,?,?,?,1,'pending',?,?,?)`, id, a.Space, p.Target.Tool, a.Member, p.Target.ID, p.Target.Option, in.Key, now.Add(10*time.Minute).UnixMilli(), e.CreatedAt, raw)
		if err != nil {
			return err
		}
		if err = s.auditControl(ctx, tx, a, p, id, "pending"); err != nil {
			return err
		}
		r, err := s.visibleControl(ctx, tx, a, id)
		out = r.ControlRecord
		return err
	})
	if err != nil {
		return api.ControlRecord{}, err
	}
	return out, nil
}
