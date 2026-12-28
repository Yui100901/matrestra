package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const advance = "advance_mail"
const timerID = "notifications.advance"

func (s *Service) Register(w *work.Worker) {
	w.Timers = append(w.Timers, work.Schedule{ID: timerID, Every: time.Second, EnabledOnly: true,
		Spec: work.Spec{Module: moduleID, Kind: advance, Recovery: work.Retry},
		Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
			if maskErr != nil {
				return false, maskErr
			}
			err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notification_mail WHERE instr(?, '|'||space_id||'|')=0 AND (state='queued' AND next_at<=?))
 OR EXISTS(SELECT 1 FROM notification_mail WHERE state='sending' AND updated_at<=?)`, stopped, now.UnixMilli(), now.Add(-time.Minute).UnixMilli()).Scan(&due)
			return due, err
		}})
	w.Handlers[work.Route{Module: moduleID, Name: advance}] = s.AdvanceNotificationMail
	w.Parallelism = max(w.Parallelism, 2)
}

func (s *Service) outcome(ctx context.Context, tx *sql.Tx, v item, state, reason string, next int64) error {
	if state == "queued" {
		if err := s.Bus.RequireSpace(ctx, tx, v.Space); errors.Is(err, work.ErrUnavailable) {
			state, reason, next = "cancelled", "suspended", 0
		} else if err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `UPDATE notification_mail SET state=?,reason=?,updated_at=?,next_at=?
 WHERE space_id=? AND id=? AND state='sending' AND attempts=?`, state, reason, s.Bus.Now().UnixMilli(), next, v.Space, v.ID, v.Attempts)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	trace := work.Trace{Space: v.Space, Subject: v.Member, Actor: "scheduler", Target: v.ID, Cause: v.ID}
	status := "ok"
	switch state {
	case "unknown":
		status = "unknown"
	case "failed", "queued":
		status = "failed"
	case "cancelled":
		status = "denied"
	}
	return s.Bus.Audit(ctx, tx, trace, "notifications.mail."+state, status)
}

func (s *Service) claim(ctx context.Context, tx *sql.Tx, job string) (item, channel, error) {
	var v item
	var c channel
	now := s.Bus.Now()
	var space, id string
	// A re-leased job or a lost receipt has no reliable SMTP outcome.
	// The previous attempt must be reconciled; never blindly resend it.
	err := tx.QueryRowContext(ctx, `SELECT space_id,id FROM notification_mail WHERE state='sending' AND
 (job_id=? OR updated_at<=?) ORDER BY updated_at LIMIT 1`, job, now.Add(-time.Minute).UnixMilli()).Scan(&space, &id)
	if err == nil {
		stale, err := readItem(ctx, tx, space, id)
		if err != nil {
			return v, c, err
		}
		return v, c, s.outcome(ctx, tx, stale, "unknown", "interrupted", 0)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return v, c, err
	}
	// Rate-limited verification codes expire in ten minutes. Seek the
	// oldest eligible code first, without sorting a backlog of alerts.
	stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
	if maskErr != nil {
		return v, c, maskErr
	}
	err = tx.QueryRowContext(ctx, `SELECT space_id,id FROM notification_mail WHERE instr(?, '|'||space_id||'|')=0 AND (state='queued' AND kind='verify'
 AND next_at<=?) ORDER BY next_at,seq LIMIT 1`, stopped, now.UnixMilli()).Scan(&space, &id)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx, `SELECT space_id,id FROM notification_mail WHERE instr(?, '|'||space_id||'|')=0 AND (state='queued' AND next_at<=?) ORDER BY next_at,seq LIMIT 1`, stopped, now.UnixMilli()).Scan(&space, &id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return v, c, nil
	}
	if err != nil {
		return v, c, err
	}
	v, err = readItem(ctx, tx, space, id)
	if err != nil {
		return v, c, err
	}
	c, err = readChannel(ctx, tx, space)
	if err != nil {
		return v, c, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE notification_mail SET state='sending',attempts=attempts+1,updated_at=?,job_id=?,next_at=0 WHERE id=? AND state='queued'`, now.UnixMilli(), job, id)
	v.Attempts++
	return v, c, err
}

func (s *Service) prepare(ctx context.Context, tx *sql.Tx, v item, c channel) (transport.Message, error) {
	var m transport.Message
	if err := s.Bus.RequireSpace(ctx, tx, v.Space); err != nil {
		return m, err
	}
	if err := s.Bus.Require(ctx, tx, moduleID); err != nil {
		return m, err
	}
	current, err := s.liveChannel(ctx, tx, v.Space)
	if err != nil {
		return m, err
	}
	if current != c || v.Channel != c.Settings.Revision {
		return m, access.ErrConflict
	}
	latest, err := readItem(ctx, tx, v.Space, v.ID)
	if err != nil {
		return m, err
	}
	if latest.State != "sending" || latest.Attempts != v.Attempts {
		return m, access.ErrConflict
	}
	p, err := s.recipient(ctx, tx, v)
	if err != nil {
		return m, err
	}
	m.ID, m.Kind = v.ID, v.Kind
	if v.Kind == "verify" {
		m.Code = s.code(p)
	}
	m.To, err = s.address(p, v.Kind == "verify")
	return m, err
}

func (s *Service) AdvanceNotificationMail(ctx context.Context, j work.Job) (work.Command, error) {
	var v item
	var c channel
	if err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		v, c, err = s.claim(ctx, tx, j.ID)
		return err
	}); err != nil {
		return nil, err
	}
	if v.ID == "" {
		return nil, nil
	}
	var msg transport.Message
	state, reason := "cancelled", "authority"
	var next int64
	if c.Settings.Enabled && c.Settings.Revision == v.Channel {
		err := s.Vault.WithConsumer(ctx, c.Owner, c.Settings.CredentialID, c.use(), func(ctx context.Context, tx *sql.Tx) error {
			var err error
			msg, err = s.prepare(ctx, tx, v, c)
			return err
		}, func(secret []byte) error {
			switch s.Sender.Send(ctx, c.Settings, secret, msg) {
			case transport.Accepted:
				state, reason = "sent", ""
			case transport.Rejected:
				state, reason = "failed", "rejected"
			case transport.Retry:
				state, reason = "failed", "temporary"
				if v.Attempts < 3 {
					state = "queued"
					next = s.Bus.Now().Add(time.Duration(30*v.Attempts*v.Attempts) * time.Second).UnixMilli()
				}
			default:
				state, reason = "unknown", "receipt"
			}
			return nil
		})
		if err != nil && !unavailable(err) {
			return nil, err
		}
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		return s.outcome(ctx, tx, v, state, reason, next)
	}, nil
}
