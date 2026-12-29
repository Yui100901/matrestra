package work

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/internal/platform/store/dbgen"
)

type Metrics struct {
	Queued, Leased, Pending, Failures, Lost, Review int64
	OldestWaitMS                                    int64
}

func (b *Bus) Metrics(ctx context.Context) (Metrics, error) {
	var m Metrics
	err := b.DB.Read().QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM jobs WHERE state='queued'),
  (SELECT count(*) FROM jobs WHERE state='leased'),
  (SELECT count(*) FROM outbox WHERE state='pending'),
  (SELECT count(*) FROM audit_records WHERE outcome='failed' OR action='job.failed'),
  (SELECT count(*) FROM audit_records WHERE action='job.lost'),
  (SELECT count(*) FROM jobs WHERE state IN ('review','verify'))+(SELECT count(*) FROM outbox WHERE state='review'),
  coalesce((SELECT max(0,?-min(due_at)) FROM jobs WHERE state='queued'),0)`, b.Now().UnixMilli()).Scan(
		&m.Queued, &m.Leased, &m.Pending, &m.Failures, &m.Lost, &m.Review, &m.OldestWaitMS)
	return m, err
}

type Pending struct{ Kind, ID, Consumer, Module, State, Cause string }
type Report struct {
	Instance string
	Frozen   bool
	Pending  []Pending
	Metrics  Metrics
}

var ErrReview = errors.New("unresolved work or invalid reconciliation")

func (b *Bus) Report(ctx context.Context) (Report, error) {
	inst, err := dbgen.New(b.DB.Read()).Instance(ctx)
	if err != nil {
		return Report{}, err
	}
	r := Report{Instance: inst.InstanceID, Frozen: inst.Frozen != 0, Pending: []Pending{}}
	r.Metrics, err = b.Metrics(ctx)
	if err != nil {
		return Report{}, err
	}
	rows, err := b.DB.Read().QueryContext(ctx, `SELECT 'job',id,'',module,state,cause FROM jobs
 WHERE state IN ('queued','leased','verify','review')
 UNION ALL SELECT 'event',id,consumer,module,state,cause FROM outbox WHERE state IN ('pending','review')
 UNION ALL SELECT 'request',id,'',module,'awaiting',cause FROM module_requests WHERE received_at IS NULL AND abandoned_at IS NULL
 ORDER BY 1,2,3`)
	if err != nil {
		return Report{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var p Pending
		if err := rows.Scan(&p.Kind, &p.ID, &p.Consumer, &p.Module, &p.State, &p.Cause); err != nil {
			return Report{}, err
		}
		r.Pending = append(r.Pending, p)
	}
	return r, rows.Err()
}

// Reconcile is an offline operator acknowledgement, never an instruction to
// replay an external action. It is not available from the web API.
func (b *Bus) Reconcile(ctx context.Context, item Pending, confirmed bool) error {
	return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		inst, err := dbgen.New(tx).Instance(ctx)
		if err != nil {
			return err
		}
		var t Trace
		t.Actor = "local"
		t.Subject = "operator"
		action, outcome := "reconcile."+item.Kind, "failed"
		if confirmed {
			outcome = "ok"
		}
		switch item.Kind {
		case "job":
			var state, recovery string
			err := tx.QueryRowContext(ctx, "SELECT space_id,target,cause,state,recovery FROM jobs WHERE id=?", item.ID).Scan(&t.Space, &t.Target, &t.Cause, &state, &recovery)
			if err != nil || !(state == "review" || state == "verify" || inst.Frozen != 0 && (state == "queued" || state == "leased")) {
				return ErrReview
			}
			// The owner explicitly retained an uncertain external result. A
			// generic abandonment supplies no independent evidence of its fate.
			if state == "verify" && recovery == Retry && !confirmed {
				return ErrReview
			}
			result := "failed"
			if confirmed {
				result = "done"
			}
			_, err = tx.ExecContext(ctx, "UPDATE jobs SET state=?,holder='',lease_until=0,generation=generation+1 WHERE id=?", result, item.ID)
			if err != nil {
				return err
			}
			if confirmed {
				check := t
				check.Target = item.ID
				if err := b.Audit(ctx, tx, check, "reconcile.job.checked", "ok"); err != nil {
					return err
				}
			}
		case "request":
			// A lost receipt can only be abandoned explicitly. Acknowledging a
			// successful operation must go through its owning module's adapter.
			if confirmed {
				return ErrReview
			}
			err := tx.QueryRowContext(ctx, `SELECT space_id,id,cause FROM module_requests r
    JOIN module_states s ON r.module=s.module WHERE r.id=? AND (?<>0 OR s.state='draining'
     OR EXISTS (SELECT 1 FROM platform_space_states x WHERE x.space_id=r.space_id AND x.state='draining'))
     AND r.received_at IS NULL AND r.abandoned_at IS NULL`, item.ID, inst.Frozen).Scan(&t.Space, &t.Target, &t.Cause)
			if err != nil {
				return ErrReview
			}
			if _, err := tx.ExecContext(ctx, "UPDATE module_requests SET abandoned_at=? WHERE id=?", b.Now().UnixMilli(), item.ID); err != nil {
				return err
			}
		case "event":
			var state string
			err := tx.QueryRowContext(ctx, "SELECT space_id,target,cause,state FROM outbox WHERE id=? AND consumer=?", item.ID, item.Consumer).Scan(&t.Space, &t.Target, &t.Cause, &state)
			if err != nil || !(state == "review" || inst.Frozen != 0 && state == "pending") {
				return ErrReview
			}
			result := "dismissed"
			if confirmed {
				result = "delivered"
				if _, err := tx.ExecContext(ctx, `INSERT INTO inbox(consumer,message_id,received_at) VALUES(?,?,?)
      ON CONFLICT(consumer,message_id) DO NOTHING`, item.Consumer, item.ID, b.Now().UnixMilli()); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE outbox SET state=? WHERE id=? AND consumer=?", result, item.ID, item.Consumer); err != nil {
				return err
			}
		default:
			return ErrReview
		}
		return b.Audit(ctx, tx, t, action, outcome)
	})
}

func (b *Bus) Resume(ctx context.Context, instance string) error {
	return b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		q := dbgen.New(tx)
		row, err := q.Instance(ctx)
		if err != nil || row.InstanceID != instance || row.Frozen == 0 {
			return ErrReview
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM jobs WHERE state IN ('queued','leased','review','verify'))
    +(SELECT count(*) FROM outbox WHERE state IN ('pending','review'))
    +(SELECT count(*) FROM module_requests WHERE received_at IS NULL AND abandoned_at IS NULL)`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return ErrReview
		}
		if b.BeforeResume != nil {
			if err := b.BeforeResume(ctx, tx); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM module_plans"); err != nil {
			return err
		}
		if err := q.SetFrozen(ctx, 0); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE schedules SET next_at=?+interval_ms", b.Now().UnixMilli())
		if err != nil {
			return err
		}
		return b.Audit(ctx, tx, Trace{"platform", "local", "operator", instance, instance}, "reconcile.resume", "ok")
	})
}
