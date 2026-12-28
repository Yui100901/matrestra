package work

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Event carries a reference; authoritative data stays with its owner. Each
// consumer processes a given ID at most once inside its local transaction.
type Event struct{ ID, Consumer, Module, Topic string }
type Message struct {
	Event
	Space, Target, Cause string
	Attempts             int
}
type Consumer func(context.Context, *sql.Tx, Message) error

func (b *Bus) Publish(ctx context.Context, tx *sql.Tx, t Trace, e Event) error {
	if !valid(e.ID, e.Consumer, e.Module, e.Topic, t.Space, t.Target, t.Cause) {
		return ErrInvalid
	}
	if err := b.gate(ctx, tx, e.Module); err != nil {
		return err
	}
	if err := b.RequireSpace(ctx, tx, t.Space); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM outbox WHERE state='pending'").Scan(&n); err != nil {
		return err
	}
	if n >= b.Limit {
		return ErrFull
	}
	now := b.Now().UnixMilli()
	result, err := tx.ExecContext(ctx, `INSERT INTO outbox(id,consumer,module,space_id,topic,target,cause,created_at,available_at,state)
 VALUES (?,?,?,?,?,?,?,?,?,'pending') ON CONFLICT(consumer,id) DO NOTHING`, e.ID, e.Consumer, e.Module, t.Space, e.Topic, t.Target, t.Cause, now, now)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrDuplicate
	}
	return nil
}

// Deliver commits the inbox key, the consumer's effect, and acknowledgement
// together. Roll back consumer changes before recording failed attempts.
func (b *Bus) Deliver(ctx context.Context, module, consumer string, handle Consumer) (bool, error) {
	var found bool
	var handlerErr error
	err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := b.running(ctx, tx); err != nil {
			return err
		}
		if err := b.gate(ctx, tx, module); err != nil {
			return err
		}
		now := b.Now()
		msg := Message{Event: Event{Module: module, Consumer: consumer}}
		err := tx.QueryRowContext(ctx, `SELECT id,topic,space_id,target,cause,attempts FROM outbox
 WHERE consumer=? AND module=? AND state='pending' AND available_at<=?
 AND NOT EXISTS (SELECT 1 FROM platform_space_states x WHERE x.space_id=outbox.space_id AND x.state!='active')
 ORDER BY available_at,created_at,id LIMIT 1`, consumer, module, now.UnixMilli()).Scan(
			&msg.ID, &msg.Topic, &msg.Space, &msg.Target, &msg.Cause, &msg.Attempts)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		if _, err := tx.ExecContext(ctx, "SAVEPOINT delivery"); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO inbox(consumer,message_id,received_at) VALUES(?,?,?)
   ON CONFLICT(consumer,message_id) DO NOTHING`, consumer, msg.ID, now.UnixMilli())
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		state, outcome := "delivered", "ok"
		available := now
		if n == 1 {
			handlerErr = handle(ctx, tx, msg)
		}
		if handlerErr != nil {
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO delivery"); err != nil {
				return err
			}
			state, outcome = "pending", "failed"
			if msg.Attempts+1 >= b.MaxAttempts {
				state = "review"
			}
			available = now.Add(time.Second << min(msg.Attempts, 6))
		}
		if _, err := tx.ExecContext(ctx, "RELEASE delivery"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE outbox SET state=?,attempts=attempts+1,available_at=?
   WHERE consumer=? AND id=?`, state, available.UnixMilli(), consumer, msg.ID); err != nil {
			return err
		}
		return b.Audit(ctx, tx, Trace{msg.Space, "worker", consumer, msg.Target, msg.Cause}, "event."+state, outcome)
	})
	return found, errors.Join(err, handlerErr)
}
