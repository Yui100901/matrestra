package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events/domain"
	"github.com/Yui100901/matrestra/internal/modules/telemetry/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

const consumer = "devices.events"

func (s *Service) emit(ctx context.Context, tx *sql.Tx, space string, n api.Node, change domain.Change, policy *api.Window) error {
	r := change.Reading
	v := api.DeviceEvent{ID: rand.Text(), NodeID: n.ID, NodeRevision: n.Revision, Capability: n.Version, Field: r.Kind + "." + r.Key,
		Kind: change.Kind, At: s.Bus.Now().UnixMilli(), SampledAt: r.SampledAt, FreshUntil: r.FreshUntil, RecordID: r.ID, ValueJSON: r.ValueJSON,
		Cycle: change.Cycle}
	if policy != nil {
		v.PolicyRevision = policy.Revision
	}
	if policy != nil && (change.Kind == "sustained" || change.Kind == "recovery") {
		value, err := strconv.ParseFloat(r.ValueJSON, 64)
		if err != nil {
			return err
		}
		detail, err := s.Resolve(ctx, tx, space, n.ID)
		if err != nil {
			return err
		}
		if detail.ID != n.ID || detail.Revision != n.Revision || detail.Version != n.Version {
			return access.ErrConflict
		}
		for _, field := range detail.Schema.Properties {
			if field.Key == r.Key {
				v.Alarm = &api.AlarmSnapshot{Value: value, Unit: field.Unit, Above: policy.Above, Below: policy.Below, Seconds: policy.Seconds}
				break
			}
		}
	}
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO event_feed(id,space_id,node_id,field,kind,record_id,body) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(space_id,node_id,record_id,kind) DO NOTHING`, v.ID, space, n.ID, v.Field, v.Kind, r.ID, body)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return err
	}
	trace := work.Trace{Space: space, Target: n.ID, Actor: "events", Subject: "events", Cause: r.ID}
	return s.Bus.Publish(ctx, tx, trace, work.Event{ID: v.ID, Consumer: consumer, Module: "events", Topic: v.Kind})
}

// Observe is called from the verified reading writer. The optional journal
// can be absent without preventing the collection of raw history.
func (s *Service) Observe(ctx context.Context, tx *sql.Tx, f contract.Fact) error {
	if err := s.Bus.Require(ctx, tx, "events"); err != nil {
		if errors.Is(err, work.ErrUnavailable) {
			return nil
		}
		return err
	}
	r := f.Reading
	if r.Quality != "good" || r.Stale || r.FreshUntil <= s.Bus.Now().UnixMilli() {
		return nil
	}
	if r.Kind == "event" && r.Disposition == "event" {
		return s.emit(ctx, tx, f.Space, f.Node, domain.Change{Kind: "event", Reading: r}, nil)
	}
	if r.Kind != "property" || r.Disposition != "current" {
		return nil
	}
	w, err := window(ctx, tx, f.Space, f.Node.ID, r.Key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !w.Window.Status.Policy.Enabled {
		return nil
	}
	return s.advance(ctx, tx, f.Space, w, f.Node, &r)
}

func (s *Service) advance(ctx context.Context, tx *sql.Tx, space string, w watcher, n api.Node, r *api.Reading) error {
	p := w.Window.Status.Policy
	valid := p.NodeRevision == n.Revision && n.ID == p.NodeID
	if valid {
		ok, err := s.live(ctx, tx, w.Owner, n, "property."+p.Key, "events.manage")
		if err != nil {
			return err
		}
		valid = ok
	}
	if !valid {
		p.Enabled = false
		p.Revision++
		w.Window = domain.New(p)
		return storeWindow(ctx, tx, space, w)
	}
	now := s.Bus.Now().UnixMilli()
	var changes []domain.Change
	if r == nil {
		changes = w.Window.Tick(now)
	} else {
		value, err := strconv.ParseFloat(r.ValueJSON, 64)
		if err != nil {
			return err
		}
		changes = w.Window.Observe(*r, value, now)
	}
	for _, change := range changes {
		if err := s.emit(ctx, tx, space, n, change, &p); err != nil {
			return err
		}
	}
	return storeWindow(ctx, tx, space, w)
}

func (s *Service) sweep(ctx context.Context, tx *sql.Tx) error {
	stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
	if maskErr != nil {
		return maskErr
	}
	rows, err := tx.QueryContext(ctx, "SELECT space_id,payload FROM event_windows WHERE instr(?, '|'||space_id||'|')=0 AND (enabled=1 AND next_at BETWEEN 1 AND ?) ORDER BY next_at,node_id,field LIMIT 32", stopped, s.Bus.Now().UnixMilli())
	if err != nil {
		return err
	}
	type item struct {
		space string
		w     watcher
	}
	var due []item
	for rows.Next() {
		var raw []byte
		var v item
		if err := rows.Scan(&v.space, &raw); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal(raw, &v.w); err != nil {
			rows.Close()
			return err
		}
		due = append(due, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, v := range due {
		n, err := s.Resolve(ctx, tx, v.space, v.w.Window.Status.Policy.NodeID)
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		if err = s.advance(ctx, tx, v.space, v.w, n.Node, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Register(w *work.Worker) {
	w.Consumers[work.Route{Module: "events", Name: consumer}] = s.deliver
	w.Timers = append(w.Timers, work.Schedule{ID: "events.deadlines", Every: time.Second, Spec: work.Spec{Module: "events", Kind: "tick", Recovery: work.Retry},
		Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
			var due bool
			stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
			if maskErr != nil {
				return false, maskErr
			}
			err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM event_windows WHERE instr(?, '|'||space_id||'|')=0 AND (enabled=1 AND next_at BETWEEN 1 AND ?))", stopped, now.UnixMilli()).Scan(&due)
			return due, err
		}})
	w.Handlers[work.Route{Module: "events", Name: "tick"}] = func(context.Context, work.Job) (work.Command, error) { return s.sweep, nil }
}
