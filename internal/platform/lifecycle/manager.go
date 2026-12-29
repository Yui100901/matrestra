// Package lifecycle separates compiled modules, runtime admission and actor
// permissions. State transitions and new admissions share SQLite's writer.
package lifecycle

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const (
	Enabled  = "enabled"
	Disabled = "disabled"
	Draining = "draining"
)

var (
	ErrImpact       = errors.New("configuration impact unavailable")
	ErrNotInstalled = errors.New("not installed: replace package and restart")
	ErrDenied       = errors.New("denied")
	ErrConflict     = errors.New("expired or stale impact confirmation")
	ErrBlocked      = errors.New("module dependency or pending work")
)

type Identity struct{ Space, Actor, Subject, Revision string }
type Authorize func(context.Context, *sql.Tx, string, string) (Identity, error)

// SpaceChecks are registered once at startup. They read local policy in
// List's authorization transaction, without opening a network connection.
type SpaceChecks map[string]func(context.Context, *sql.Tx, string) ([]api.ModuleCheck, error)
type Manager struct {
	bus       *work.Bus
	defs      []module.Definition
	compiled  map[string]module.Bundle
	authorize Authorize
	// CanSummarize is optional. Without a scope check all totals stay hidden.
	CanSummarize func(context.Context, *sql.Tx, []string) (bool, error)
	SpaceChecks  SpaceChecks
}
type Status = api.ModuleStatus
type Impact = api.ModuleImpact

func New(ctx context.Context, b *work.Bus, installed []module.Bundle, auth Authorize) (*Manager, error) {
	m := &Manager{bus: b, compiled: map[string]module.Bundle{}, authorize: auth, SpaceChecks: SpaceChecks{}}
	var defs []module.Definition
	for _, bundle := range installed {
		d, err := module.Parse(bundle.Manifest)
		if err != nil {
			return nil, err
		}
		defs = append(defs, d)
		m.compiled[d.ID] = bundle
	}
	var err error
	m.defs, err = module.Resolve(defs)
	if err != nil {
		return nil, err
	}
	if err := b.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		for _, d := range m.defs {
			state := Disabled
			if required(d.ID) {
				state = Enabled
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO module_states(module,state,revision,updated_at) VALUES(?,?,1,?)
     ON CONFLICT(module) DO NOTHING`, d.ID, state, b.Now().UnixMilli())
			if err != nil {
				return err
			}
		}
		statuses, err := m.statuses(ctx, tx)
		if err != nil {
			return err
		}
		for _, s := range statuses {
			if required(s.ID) && s.State != Enabled {
				return ErrBlocked
			}
			if s.State != Disabled {
				for _, dep := range s.Requires {
					if statuses[dep].State != Enabled {
						return ErrBlocked
					}
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	b.Gate = m.Gate
	return m, nil
}

func required(id string) bool { return id == "platform" || id == "iam" }

func (m *Manager) identity(ctx context.Context, tx *sql.Tx, permission, id string) (Identity, error) {
	if m.authorize == nil {
		return Identity{}, ErrDenied
	}
	who, err := m.authorize(ctx, tx, permission, id)
	if err != nil || who.Subject == "" || who.Actor == "" || who.Space == "" || who.Revision == "" {
		return Identity{}, ErrDenied
	}
	return who, nil
}

func (m *Manager) statuses(ctx context.Context, tx *sql.Tx) (map[string]Status, error) {
	out := map[string]Status{}
	for _, d := range m.defs {
		status := Status{ID: d.ID, Requires: append([]string{}, d.Requires...), Ports: append([]string{}, d.Ports...), Settings: append([]string{}, d.Settings...)}
		if err := tx.QueryRowContext(ctx, "SELECT state,revision FROM module_states WHERE module=?", d.ID).Scan(&status.State, &status.Revision); err != nil {
			return nil, err
		}
		out[d.ID] = status
	}
	return out, nil
}

func (m *Manager) List(ctx context.Context) ([]Status, error) {
	var result []Status
	err := m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		who, err := m.identity(ctx, tx, "platform.modules", "platform")
		if err != nil {
			return err
		}
		states, err := m.statuses(ctx, tx)
		if err != nil {
			return err
		}
		// The offline CLI report also carries operation, subject and
		// consumer identifiers. Only project current-space counts here.
		var jobs, events, requests int
		if err = tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM jobs WHERE state IN ('verify','review') AND space_id=?),
 (SELECT count(*) FROM outbox WHERE state='review' AND space_id=?),
 (SELECT count(*) FROM module_requests r JOIN module_states m ON m.module=r.module
  WHERE m.state='draining' AND r.space_id=? AND r.received_at IS NULL AND r.abandoned_at IS NULL)`,
			who.Space, who.Space, who.Space).Scan(&jobs, &events, &requests); err != nil {
			return err
		}
		for _, d := range m.defs {
			status := states[d.ID]
			if check := m.SpaceChecks[d.ID]; check != nil {
				status.Checks, err = check(ctx, tx, who.Space)
				if err != nil {
					return err
				}
			}
			if d.ID == "platform" {
				status.Checks = []api.ModuleCheck{
					{Code: "review_jobs", Ready: jobs == 0, Count: &jobs},
					{Code: "review_events", Ready: events == 0, Count: &events},
					{Code: "drain_receipts", Ready: requests == 0, Count: &requests},
				}
			}
			result = append(result, status)
		}
		return nil
	})
	return result, err
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func counts(ctx context.Context, tx *sql.Tx, id string) (outstanding, waiting int, err error) {
	err = tx.QueryRowContext(ctx, `SELECT
  (SELECT count(*) FROM module_requests WHERE module=? AND received_at IS NULL AND abandoned_at IS NULL)
   +(SELECT count(*) FROM jobs WHERE module=? AND state IN ('leased','verify','review')),
  (SELECT count(*) FROM jobs WHERE module=? AND state='queued')
   +(SELECT count(*) FROM outbox WHERE module=? AND state IN ('pending','review'))`,
		id, id, id, id).Scan(&outstanding, &waiting)
	return
}

func (m *Manager) impact(ctx context.Context, tx *sql.Tx, who Identity, id string, enable bool) (Impact, string, error) {
	states, err := m.statuses(ctx, tx)
	if err != nil {
		return Impact{}, "", err
	}
	status, ok := states[id]
	if !ok {
		return Impact{}, "", ErrNotInstalled
	}
	result := Impact{ModuleStatus: status, Enable: enable, BlockedBy: []string{}}
	result.Outstanding, result.Waiting, err = counts(ctx, tx, id)
	if err != nil {
		return result, "", err
	}
	if required(id) || status.State == Draining || (status.State == Enabled) == enable {
		result.BlockedBy = append(result.BlockedBy, "state")
	}
	if enable {
		for _, dep := range status.Requires {
			if states[dep].State != Enabled {
				result.BlockedBy = append(result.BlockedBy, dep)
			}
		}
	} else {
		for _, d := range m.defs {
			if states[d.ID].State != Disabled && slices.Contains(d.Requires, id) {
				result.BlockedBy = append(result.BlockedBy, d.ID)
			}
		}
		if result.Waiting > 0 {
			result.BlockedBy = append(result.BlockedBy, "pending_work")
		}
	}
	var configurationStamp string
	if inspect := m.compiled[id].DisableImpact; !enable && status.State == Enabled && inspect != nil {
		changes, err := inspect(ctx, tx, who.Space)
		if err != nil || changes.Fingerprint == "" {
			return Impact{}, "", ErrImpact
		}
		configurationStamp = changes.Fingerprint
		for _, item := range changes.Counts {
			view := api.ModuleConfiguration{Code: item.Code}
			if m.CanSummarize != nil && len(item.Require) > 0 {
				visible, err := m.CanSummarize(ctx, tx, item.Require)
				if err != nil {
					return Impact{}, "", ErrImpact
				}
				if visible {
					view.Count = &item.Count
				}
			}
			result.Configurations = append(result.Configurations, view)
		}
	}
	// Include every provider revision, even when a dependency has just been
	// disabled and re-enabled, plus the membership and authorization revision.
	data, err := json.Marshal([]any{who, result, states, configurationStamp})
	return result, digest(data), err
}

func (m *Manager) Preview(ctx context.Context, id string, enable bool) (Impact, error) {
	var result Impact
	err := m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		who, err := m.identity(ctx, tx, "platform.modules", id)
		if err != nil {
			return err
		}
		if err = m.bus.RequireSpace(ctx, tx, who.Space); err != nil {
			return err
		}
		view, hash, err := m.impact(ctx, tx, who, id, enable)
		if err != nil {
			return err
		}
		result = view
		if len(view.BlockedBy) > 0 {
			return nil
		}
		now := m.bus.Now()
		result.ExpiresAt = now.Add(time.Minute).UnixMilli()
		result.Token = rand.Text()
		if _, err := tx.ExecContext(ctx, "DELETE FROM module_plans WHERE expires_at<=?", now.UnixMilli()); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO module_plans VALUES (?,?,?,?,?)", digest([]byte(result.Token)), id, enable, hash, result.ExpiresAt)
		return err
	})
	if err != nil {
		return Impact{}, err
	}
	return result, nil
}

func (m *Manager) Apply(ctx context.Context, token string) (string, error) {
	var state string
	err := m.bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var id, old string
		var enable bool
		now := m.bus.Now().UnixMilli()
		err := tx.QueryRowContext(ctx, "SELECT module,enable,fingerprint FROM module_plans WHERE token_hash=? AND expires_at>?", digest([]byte(token)), now).Scan(&id, &enable, &old)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrConflict
		}
		if err != nil {
			return err
		}
		who, err := m.identity(ctx, tx, "platform.modules", id)
		if err != nil {
			return err
		}
		if err = m.bus.RequireSpace(ctx, tx, who.Space); err != nil {
			return err
		}
		view, hash, err := m.impact(ctx, tx, who, id, enable)
		if err != nil {
			return err
		}
		if old != hash {
			return ErrConflict
		}
		if len(view.BlockedBy) > 0 {
			return ErrBlocked
		}
		if stop := m.compiled[id].OnDisable; !enable && stop != nil {
			if err := stop(ctx, tx); err != nil {
				return err
			}
		}
		state = Disabled
		if enable {
			state = Enabled
			if b := m.compiled[id]; b.Retainable && b.BeforeReinstall != nil {
				archived, err := m.bus.DB.ArchivedAt(ctx, tx, id, view.Revision)
				if err != nil {
					return err
				}
				if archived {
					if err := b.BeforeReinstall(ctx, tx); err != nil {
						return err
					}
				}
			}
			// Resume on the next interval, not at an overdue trigger.
			if _, err := tx.ExecContext(ctx, "UPDATE schedules SET next_at=?+interval_ms WHERE module=?", now, id); err != nil {
				return err
			}
		} else if view.Outstanding > 0 {
			state = Draining
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM module_plans WHERE token_hash=?", digest([]byte(token))); err != nil {
			return err
		}
		trace := work.Trace{Space: who.Space, Actor: who.Actor, Subject: who.Subject, Target: id, Cause: rand.Text()}
		return m.transition(ctx, tx, trace, state)
	})
	if err != nil {
		return "", err
	}
	return state, nil
}

func (m *Manager) transition(ctx context.Context, tx *sql.Tx, t work.Trace, state string) error {
	_, err := tx.ExecContext(ctx, "UPDATE module_states SET state=?,revision=revision+1,updated_at=? WHERE module=?", state, m.bus.Now().UnixMilli(), t.Target)
	if err != nil {
		return err
	}
	return m.bus.Audit(ctx, tx, t, "module."+state, "ok")
}
