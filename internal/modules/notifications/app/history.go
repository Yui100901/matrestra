package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func retryable(v api.MailItem) bool {
	return v.State == "failed" && v.Attempts < 6 && v.Kind != "verify"
}

func (s *Service) History(ctx context.Context, q api.MailQuery) (api.MailPage, error) {
	out := api.MailPage{Items: []api.MailItem{}}
	point := receive
	if q.All {
		point = manage
	}
	err := s.LocalRead(ctx, "notifications.history", point, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if q.Before < 0 {
			return access.ErrInvalid
		}
		rows, err := tx.QueryContext(ctx, `SELECT seq,id,kind,state,reason,attempts,updated_at,next_at,member_id FROM notification_mail
 WHERE space_id=? AND (? OR member_id=?) AND (?=0 OR seq<?) AND (?=0 OR state IN ('failed','unknown'))
 ORDER BY seq DESC LIMIT 51`, a.Space, q.All, a.Member, q.Before, q.Before, q.Failures)
		if err != nil {
			return err
		}
		defer rows.Close()
		var cursor int64
		for rows.Next() {
			if len(out.Items) == 50 {
				out.Next = cursor
				break
			}
			var v api.MailItem
			var member string
			if err := rows.Scan(&cursor, &v.ID, &v.Kind, &v.State, &v.Reason, &v.Attempts, &v.At, &v.NextAt, &member); err != nil {
				return err
			}
			// Channel operators see delivery state only. A row never exposes
			// an email address, recipient ID, resource ID or SMTP response.
			v.CanRetry = retryable(v)
			if member != a.Member {
				v.Kind = "delivery"
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.MailPage{}, err
	}
	return out, nil
}

const reconcile = "notifications.reconcile"

type decision struct {
	Input api.MailDecision
	Item  item
}

func (s *Service) review(ctx context.Context, tx *sql.Tx, a access.Subject, in api.MailDecision) (decision, error) {
	v, err := readItem(ctx, tx, a.Space, in.ID)
	if err != nil {
		return decision{}, err
	}
	switch in.Action {
	case "confirmed", "abandoned":
		if v.State != "unknown" {
			return decision{}, access.ErrConflict
		}
	case "retry":
		if !retryable(v.MailItem) {
			return decision{}, access.ErrConflict
		}
		c, err := s.liveChannel(ctx, tx, a.Space)
		if err != nil {
			return decision{}, err
		}
		if c.Settings.Revision != v.Channel {
			return decision{}, access.ErrConflict
		}
		if _, err := s.recipient(ctx, tx, v); err != nil {
			return decision{}, err
		}
	default:
		return decision{}, access.ErrInvalid
	}
	return decision{in, v}, nil
}
func (s *Service) ReviewDecision(ctx context.Context, in api.MailDecisionReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, reconcile, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.review(ctx, tx, a, in.Decision)
	})
}
func (s *Service) ApplyDecision(ctx context.Context, in api.MailDecisionApply) (api.MailItem, error) {
	var out api.MailItem
	err := s.Run(ctx, reconcile, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.review(ctx, tx, a, in.Decision)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, reconcile, d); err != nil {
			return err
		}
		out = d.Item.MailItem
		out.State, out.At, out.Reason = d.Input.Action, s.Bus.Now().UnixMilli(), "manual"
		if out.State == "retry" {
			out.State = "queued"
			out.NextAt = out.At
		}
		_, err = tx.ExecContext(ctx, `UPDATE notification_mail SET state=?,updated_at=?,next_at=?,reason=? WHERE space_id=? AND id=?`, out.State, out.At, out.NextAt, out.Reason, a.Space, out.ID)
		if err != nil {
			return err
		}
		if err = s.Audit(ctx, tx, a, reconcile+"."+d.Input.Action, out.ID); err != nil {
			return err
		}
		out.Kind = "delivery"
		return nil
	})
	if err != nil {
		return api.MailItem{}, err
	}
	return out, nil
}
