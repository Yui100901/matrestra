package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func newExternalToken() (string, []byte, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return "", nil, err
	}
	value := base64.RawURLEncoding.EncodeToString(key[:])
	digest := sha256.Sum256([]byte(value))
	return value, digest[:], nil
}

// Bind the impact ticket to the exact schedule, resource revisions and
// assignment decision. The token is generated only after consuming it.
type externalImpact struct {
	Change        api.ExternalJobChange
	Next          int64
	Waiting       int
	State, Result string
}

func externalAction(v string) (string, error) {
	switch v {
	case "create", "pause", "resume", "rotate", "revoke", "assign":
		return "delivery.external." + v, nil
	}
	return "", access.ErrInvalid
}

func (s *Service) inspectExternal(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ExternalJobChange) (externalImpact, error) {
	out := externalImpact{Change: c}
	if c.Action == "create" {
		if err := s.externalAccess(ctx, tx, a, c.ExternalJobScope, true); err != nil {
			return out, err
		}
		if c.ID != "" || c.Revision != 0 || c.ReceiptID != "" || c.PlannedAt != 0 || strings.TrimSpace(c.Name) == "" ||
			strings.TrimSpace(c.Name) != c.Name || !validExternalText(c.Name, 120) || !validExternalText(c.Cron, 128) || c.RequestID == "" {
			return out, access.ErrInvalid
		}
		id, err := access.CreationID(a, "delivery.external.create", c.RequestID)
		if err != nil {
			return out, err
		}
		var used bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_external_jobs WHERE id=?)", id).Scan(&used); err != nil {
			return out, err
		}
		if used {
			return out, access.ErrConflict
		}
		out.Next, err = externalNext(c.Cron, c.TimeZone, c.GraceMinutes, s.Bus.Now().UnixMilli())
		return out, err
	}
	if c.RequestID != "" || c.Name != "" || c.Cron != "" || c.TimeZone != "" || c.GraceMinutes != 0 || c.Subscribe ||
		c.Action != "assign" && (c.ReceiptID != "" || c.PlannedAt != 0) {
		return out, access.ErrInvalid
	}
	j, err := s.externalJob(ctx, tx, a, c.ExternalJobRef, true)
	if err != nil {
		return out, err
	}
	switch c.Action {
	case "pause":
		if !j.Enabled {
			return out, access.ErrConflict
		}
		err = tx.QueryRowContext(ctx, "SELECT count(*) FROM delivery_external_cycles WHERE job_id=? AND state='waiting'", j.ID).Scan(&out.Waiting)
	case "resume":
		if j.Enabled {
			return out, access.ErrConflict
		}
		if j.HasToken {
			if err := s.externalAccess(ctx, tx, j.actor, j.ExternalJobScope, true); err != nil {
				return out, access.ErrConflict
			}
		}
		out.Next, err = externalNext(j.Cron, j.TimeZone, j.GraceMinutes, s.Bus.Now().UnixMilli())
	case "rotate":
	case "revoke":
		if !j.HasToken {
			return out, access.ErrConflict
		}
	case "assign":
		if !j.Enabled || c.ReceiptID == "" || c.PlannedAt <= 0 {
			return out, access.ErrConflict
		}
		err = tx.QueryRowContext(ctx, `SELECT r.result,v.state FROM delivery_external_receipts r
 JOIN delivery_external_cycles v ON v.job_id=r.job_id AND v.due=? AND v.state<>'paused'
 WHERE r.job_id=? AND r.id=? AND r.due=0 AND (r.planned_at=0 OR r.planned_at=v.due)`,
			c.PlannedAt, j.ID, c.ReceiptID).Scan(&out.Result, &out.State)
		if errors.Is(err, sql.ErrNoRows) {
			return out, access.ErrConflict
		}
	default:
		return out, access.ErrInvalid
	}
	return out, err
}

func (s *Service) ExternalJobReview(ctx context.Context, change api.ExternalJobChange) (api.Ticket, error) {
	action, err := externalAction(change.Action)
	if err != nil {
		return api.Ticket{}, err
	}
	return s.Acknowledge(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectExternal(ctx, tx, a, change)
	})
}

func (s *Service) ExternalJobApply(ctx context.Context, in api.ExternalJobApply) (api.ExternalJobResult, error) {
	var out api.ExternalJobResult
	c := in.Change
	action, err := externalAction(c.Action)
	if err != nil {
		return out, err
	}
	err = s.Run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		plan, err := s.inspectExternal(ctx, tx, a, c)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, action, plan); err != nil {
			return err
		}
		id := c.ID
		switch c.Action {
		case "create", "rotate":
			var digest []byte
			out.Token, digest, err = newExternalToken()
			if err != nil {
				return err
			}
			raw, err := json.Marshal(a)
			if err != nil {
				return err
			}
			if c.Action == "rotate" {
				_, err = tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET digest=?,actor=?,revision=revision+1 WHERE id=?`, digest, raw, id)
				if err != nil {
					return err
				}
				break
			}
			id, err = access.CreationID(a, action, c.RequestID)
			if err != nil {
				return err
			}
			if err = insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_external_jobs(id,space_id,project_id,service,name,cron,zone,grace,
 revision,enabled,actor,digest,next_due,wake_at) VALUES(?,?,?,?,?,?,?,?,1,1,?,?,?,?) ON CONFLICT(id) DO NOTHING`,
				id, a.Space, c.ProjectID, c.Service, c.Name, c.Cron, c.TimeZone, c.GraceMinutes, raw, digest, plan.Next, plan.Next)); err != nil {
				return err
			}
			if c.Subscribe {
				if err = externalSubscription(ctx, tx, id, a, true); err != nil {
					return err
				}
			}
		case "revoke":
			_, err = tx.ExecContext(ctx, "UPDATE delivery_external_jobs SET digest=NULL,revision=revision+1 WHERE id=?", id)
		case "pause":
			err = pauseExternal(ctx, tx, id, false)
		case "resume":
			_, err = tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET enabled=1,next_due=?,wake_at=?,revision=revision+1 WHERE id=?`, plan.Next, plan.Next, id)
		case "assign":
			j, loadErr := externalRecordByID(ctx, tx, id, a.Member)
			if loadErr != nil {
				return loadErr
			}
			if err = insertedRevision(tx.ExecContext(ctx, `UPDATE delivery_external_receipts SET due=? WHERE job_id=? AND id=? AND due=0`, c.PlannedAt, id, c.ReceiptID)); err != nil {
				return err
			}
			err = s.applyExternal(ctx, tx, j, c.PlannedAt, plan.Result, s.Bus.Now().UnixMilli())
		}
		if err != nil {
			return err
		}
		j, err := externalRecordByID(ctx, tx, id, a.Member)
		if err != nil {
			return err
		}
		out.Job = j.ExternalJob
		return s.Audit(ctx, tx, a, action, id)
	})
	if err != nil {
		return api.ExternalJobResult{}, err
	}
	return out, nil
}
