package lifecycle

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Gate is used for trusted internal scheduling, not as an access decision.
func (m *Manager) Gate(ctx context.Context, tx *sql.Tx, id string) error {
	if _, ok := m.compiled[id]; !ok {
		return work.ErrUnavailable
	}
	var state string
	if err := store.Repeated(tx).QueryRowContext(ctx, "SELECT state FROM module_states WHERE module=?", id).Scan(&state); err != nil {
		return err
	}
	if state != Enabled {
		return work.ErrUnavailable
	}
	return nil
}

func (m *Manager) resolve(ctx context.Context, tx *sql.Tx, id, kind, name string, receipt bool) (Identity, error) {
	if _, ok := m.compiled[id]; !ok {
		return Identity{}, ErrNotInstalled
	}
	if err := m.Gate(ctx, tx, id); err != nil {
		if !receipt || !errors.Is(err, work.ErrUnavailable) {
			return Identity{}, err
		}
		var state string
		if err := tx.QueryRowContext(ctx, "SELECT state FROM module_states WHERE module=?", id).Scan(&state); err != nil || state != Draining {
			return Identity{}, work.ErrUnavailable
		}
	}
	for _, d := range m.defs {
		if d.ID != id {
			continue
		}
		for _, e := range d.Entries {
			if e.Kind == kind && e.Name == name {
				return m.identity(ctx, tx, e.Permission, id)
			}
		}
	}
	return Identity{}, ErrDenied
}

// Invoke guards custom listeners, timers, subscriptions, tools, permissions
// and menu lookups just like direct requests. Do not perform network IO here.
func (m *Manager) Invoke(ctx context.Context, id, kind, name string, fn func(context.Context, *sql.Tx, Identity) error) error {
	return m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		who, err := m.resolve(ctx, tx, id, kind, name, false)
		if err != nil {
			return err
		}
		if kind != "menu" {
			if err := m.bus.RequireSpace(ctx, tx, who.Space); err != nil {
				return err
			}
		}
		return fn(ctx, tx, who)
	})
}

func (m *Manager) Page(ctx context.Context, id string) (json.RawMessage, error) {
	var page json.RawMessage
	err := m.Invoke(ctx, id, "menu", id, func(_ context.Context, _ *sql.Tx, _ Identity) error {
		page = m.compiled[id].Page
		return nil
	})
	return page, err
}

// Start accepts a durable operation before returning its ID. Replaying
// receipts is idempotent, but cannot create a new admission while draining.
func (m *Manager) Start(ctx context.Context, id string) (string, error) {
	operation := rand.Text()
	err := m.Invoke(ctx, id, "route", "submit", func(ctx context.Context, tx *sql.Tx, who Identity) error {
		start := m.compiled[id].Start
		if start == nil {
			return ErrDenied
		}
		t := work.Trace{Space: who.Space, Actor: who.Actor, Subject: who.Subject, Target: operation, Cause: operation}
		if _, err := tx.ExecContext(ctx, `INSERT INTO module_requests(module,space_id,id,actor,subject,cause,admitted_at)
  VALUES(?,?,?,?,?,?,?)`, id, who.Space, operation, who.Actor, who.Subject, operation, m.bus.Now().UnixMilli()); err != nil {
			return err
		}
		if err := start(ctx, tx, who.Space, operation); err != nil {
			return err
		}
		return m.bus.Audit(ctx, tx, t, "module.accept", "ok")
	})
	if err != nil {
		return "", err
	}
	return operation, nil
}

func (m *Manager) Receipt(ctx context.Context, id, operation string) error {
	return m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		who, err := m.resolve(ctx, tx, id, "route", "receipt", true)
		if err != nil {
			return err
		}
		var at sql.NullInt64
		err = tx.QueryRowContext(ctx, `SELECT received_at FROM module_requests
   WHERE module=? AND space_id=? AND id=? AND subject=? AND actor=? AND abandoned_at IS NULL`, id, who.Space, operation, who.Subject, who.Actor).Scan(&at)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDenied
		}
		if err != nil || at.Valid {
			return err
		}
		settle := m.compiled[id].Settle
		if settle == nil {
			return ErrDenied
		}
		if err := settle(ctx, tx, who.Space, operation); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE module_requests SET received_at=?
   WHERE module=? AND space_id=? AND id=?`, m.bus.Now().UnixMilli(), id, who.Space, operation); err != nil {
			return err
		}
		t := work.Trace{Space: who.Space, Actor: who.Actor, Subject: who.Subject, Target: operation, Cause: operation}
		if err := m.bus.Audit(ctx, tx, t, "module.receipt", "ok"); err != nil {
			return err
		}
		return m.finish(ctx, tx, id)
	})
}

func (m *Manager) finish(ctx context.Context, tx *sql.Tx, id string) error {
	var state string
	if err := tx.QueryRowContext(ctx, "SELECT state FROM module_states WHERE module=?", id).Scan(&state); err != nil {
		return err
	}
	if state != Draining {
		return nil
	}
	n, waiting, err := counts(ctx, tx, id)
	if err != nil || n+waiting != 0 {
		return err
	}
	return m.transition(ctx, tx, work.Trace{Space: "platform", Actor: "worker", Subject: "worker", Target: id, Cause: rand.Text()}, Disabled)
}

// Recover runs on startup and after worker cycles. It never fabricates a
// receipt or drops an operation to get a drain unstuck.
func (m *Manager) Recover(ctx context.Context) error {
	var n int
	if err := m.bus.DB.Read().QueryRowContext(ctx, "SELECT count(*) FROM module_states WHERE state='draining'").Scan(&n); err != nil || n == 0 {
		return err
	}
	return m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, d := range m.defs {
			if err := m.finish(ctx, tx, d.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *Manager) Entries(ctx context.Context) ([]module.Entry, error) {
	entries := []module.Entry{}
	err := m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, d := range m.defs {
			if err := m.Gate(ctx, tx, d.ID); errors.Is(err, work.ErrUnavailable) {
				continue
			} else if err != nil {
				return err
			}
			for _, e := range d.Entries {
				if _, err := m.identity(ctx, tx, e.Permission, d.ID); err == nil {
					entries = append(entries, e)
				}
			}
		}
		return nil
	})
	return entries, err
}
