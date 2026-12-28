package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"regexp"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type ExternalReport struct {
	Result    string  `json:"result"`
	RunID     *string `json:"runId,omitempty"`
	PlannedAt *int64  `json:"plannedAt,omitempty"`
	Summary   string  `json:"summary,omitempty"`
}

type ExternalReportReply struct {
	ID        string `json:"id"`
	PlannedAt int64  `json:"plannedAt,omitempty"`
}

var externalID = regexp.MustCompile("^[A-Z2-7]{26}$")
var externalToken = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")

func acceptsExternalToken(digest []byte, token string) bool {
	hash := sha256.Sum256([]byte(token))
	return externalToken.MatchString(token) && subtle.ConstantTimeCompare(hash[:], digest) == 1
}

// Reject invalid callers before decoding their payload or taking a write lock.
// The transaction validates the live digest and owner again before any effect.
func (s *Service) CheckExternalToken(ctx context.Context, id, token string) error {
	if !externalID.MatchString(id) || !externalToken.MatchString(token) {
		return access.ErrSession
	}
	var digest []byte
	err := s.Bus.DB.Read().QueryRowContext(ctx, "SELECT digest FROM delivery_external_jobs WHERE id=? AND retired=0", id).Scan(&digest)
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrSession
	}
	if err != nil {
		return err
	}
	if !acceptsExternalToken(digest, token) {
		return access.ErrSession
	}
	return nil
}

func (s *Service) ReceiveExternal(ctx context.Context, id, token string, in ExternalReport) (ExternalReportReply, error) {
	var out ExternalReportReply
	if !externalID.MatchString(id) || !externalToken.MatchString(token) {
		return out, access.ErrSession
	}
	if in.Result != "SUCCESS" && in.Result != "FAILED" || !validExternalText(in.Summary, 500) {
		return out, access.ErrInvalid
	}
	result := strings.ToLower(in.Result)
	var planned int64
	if in.PlannedAt != nil {
		planned = *in.PlannedAt
		if planned <= 0 || planned > 8640000000000000 {
			return out, access.ErrInvalid
		}
	}
	var key []byte
	var label string
	if in.RunID != nil {
		if strings.TrimSpace(*in.RunID) == "" || !validExternalText(*in.RunID, 128) {
			return out, access.ErrInvalid
		}
		hash := sha256.Sum256([]byte(*in.RunID))
		key = hash[:]
		label = sanitize.Redact(*in.RunID)
	}
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		j, err := externalRecordByID(ctx, tx, id, "")
		if errors.Is(err, access.ErrDenied) || err == nil && !acceptsExternalToken(j.digest, token) {
			return access.ErrSession
		}
		if err != nil {
			return err
		}
		if err = s.externalAccess(ctx, tx, j.actor, j.ExternalJobScope, true); err != nil {
			if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || errors.Is(err, work.ErrSpaceStopped) {
				return access.ErrSession
			}
			return err
		}
		if key != nil {
			var previous string
			var original int64
			err = tx.QueryRowContext(ctx, `SELECT id,result,planned_at,due FROM delivery_external_receipts
 WHERE job_id=? AND run_key=?`, id, key).Scan(&out.ID, &previous, &original, &out.PlannedAt)
			if err == nil {
				if previous != result || original != planned {
					return access.ErrConflict
				}
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		if !j.Enabled {
			return access.ErrConflict
		}
		now := s.Bus.Now().UnixMilli()
		next, err := s.advanceExternal(ctx, tx, j, now)
		if err != nil {
			return err
		}
		due, err := externalSlot(ctx, tx, j, planned, next, now)
		if err != nil {
			return err
		}
		out = ExternalReportReply{ID: rand.Text(), PlannedAt: due}
		if _, err = tx.ExecContext(ctx, `INSERT INTO delivery_external_receipts(id,job_id,run_key,run_label,planned_at,due,result,summary,received_at)
 VALUES(?,?,?,?,?,?,?,?,?)`, out.ID, id, key, label, planned, due, result, sanitize.Redact(in.Summary), now); err != nil {
			return err
		}
		if due != 0 {
			if err = s.applyExternal(ctx, tx, j, due, result, now); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, `UPDATE delivery_external_jobs SET last_received=?,
 last_success=CASE WHEN ?='success' THEN ? ELSE last_success END WHERE id=?`, now, result, now, id); err != nil {
			return err
		}
		trace := work.Trace{Space: j.space, Actor: "external-job." + id, Subject: j.actor.Member, Target: id, Cause: out.ID}
		return s.Bus.Audit(ctx, tx, trace, "delivery.external.report", "ok")
	})
	if err != nil {
		return ExternalReportReply{}, err
	}
	return out, nil
}
