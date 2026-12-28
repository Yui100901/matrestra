package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func boundary(p api.ServicePolicy, now int64) int64 {
	if p.WindowStart > now {
		return p.WindowStart
	}
	if p.WindowEnd > now {
		return p.WindowEnd
	}
	return 0
}

type attempt struct {
	actor           access.Subject
	policy          api.ServicePolicy
	generation      int64
	direct          probe.HTTP
	networkRevision int64
}

func (s *Service) begin(ctx context.Context, tx *sql.Tx, a access.Subject, r record) (attempt, error) {
	x := attempt{actor: a, policy: r.policy, generation: r.generation + 1}
	if err := s.Background(ctx, tx, a, "services.probe", contract.Scope(r.policy.ID)); err != nil {
		return x, err
	}
	var err error
	x.direct, x.networkRevision, err = s.directForSpace(ctx, tx, a.Space)
	if err != nil {
		return x, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE service_records SET generation=? WHERE space_id=? AND id=?", x.generation, a.Space, r.policy.ID); err != nil {
		return x, err
	}
	return x, s.Audit(ctx, tx, a, "services.probe_start", r.policy.ID)
}

func (s *Service) validate(ctx context.Context, tx *sql.Tx, x attempt) error {
	if err := s.Bus.Require(ctx, tx, "services"); err != nil {
		return err
	}
	r, err := get(ctx, tx, x.actor.Space, x.policy.ID)
	if err != nil {
		return err
	}
	if x.generation != r.generation || x.policy.Revision != r.policy.Revision {
		return access.ErrConflict
	}
	var revision int64
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM service_networks WHERE space_id=?),0)", x.actor.Space).Scan(&revision); err != nil {
		return err
	}
	if revision != x.networkRevision {
		return access.ErrConflict
	}
	return s.Background(ctx, tx, x.actor, "services.probe", contract.Scope(x.policy.ID))
}

func (s *Service) collect(ctx context.Context, x attempt) ([]api.ServiceObservation, error) {
	items := make([]api.ServiceObservation, len(x.policy.Addresses))
	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(4)
	guard := func(ctx context.Context, tx *sql.Tx) error { return s.validate(ctx, tx, x) }
	for i, v := range x.policy.Addresses {
		g.Go(func() error {
			if err := s.Bus.DB.Write(ctx, guard); err != nil {
				return err
			}
			var o api.ServiceObservation
			switch v.Source {
			case "http", "https":
				o = x.direct.Collect(ctx, v)
			default:
				o = api.ServiceObservation{Stage: "collector", Cause: "inactive", Quality: "unavailable"}
				if c, ok := s.Optional[v.Source]; ok && c.Collect != nil {
					sub, cancel := context.WithTimeout(ctx, time.Duration(v.TimeoutMS)*time.Millisecond)
					defer cancel()
					start := time.Now()
					o = c.Collect(sub, x.actor, v, guard)
					o.Value = time.Since(start).Milliseconds()
					if o.Cause == "" && v.LatencyMS > 0 && o.Value > int64(v.LatencyMS) {
						o.Cause = "latency"
					}
				}
			}
			o.Source, o.Target, o.Unit, o.At, o.ID = v.Source, v.ID, "ms", s.Bus.Now().UnixMilli(), rand.Text()
			items[i] = o
			return ctx.Err()
		})
	}
	return items, g.Wait()
}

func (s *Service) Probe(ctx context.Context, in api.ServiceRef) (api.ServiceDetail, error) {
	var x attempt
	err := s.Run(ctx, "services.probe", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := get(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		if r.policy.Revision != in.Revision {
			return access.ErrConflict
		}
		if in.AddressID != "" {
			// Only narrow the set of previously approved locations. Never
			// take a URL or a host reference from a manual probe request.
			i := slices.IndexFunc(r.policy.Addresses, func(a api.ServiceAddress) bool { return a.ID == in.AddressID })
			if i < 0 {
				return access.ErrInvalid
			}
			r.policy.Addresses = r.policy.Addresses[i : i+1]
		}
		x, err = s.begin(ctx, tx, a, r)
		return err
	})
	if err != nil {
		return api.ServiceDetail{}, err
	}
	items, err := s.collect(ctx, x)
	if err != nil {
		return api.ServiceDetail{}, err
	}
	err = s.Run(ctx, "services.result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != x.actor {
			return access.ErrDenied
		}
		if err := s.validate(ctx, tx, x); err != nil {
			return err
		}
		if err := s.record(ctx, tx, a.Space, x.policy, items); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "services.probe", in.ID)
	})
	if err != nil {
		return api.ServiceDetail{}, err
	}
	return s.Detail(ctx, in)
}

func (s *Service) Register(w *work.Worker) {
	w.Timers = append(w.Timers, work.Schedule{ID: "services.tick", Spec: work.Spec{Module: "services", Kind: "tick", Recovery: work.Retry}, Every: 5 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
		var due bool
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return false, maskErr
		}
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM service_records WHERE instr(?, '|'||space_id||'|')=0 AND (next_at BETWEEN 1 AND ? OR boundary BETWEEN 1 AND ?))", stopped, now.UnixMilli(), now.UnixMilli()).Scan(&due)
		return due, err
	}})
	w.Handlers[work.Route{Module: "services", Name: "tick"}] = func(context.Context, work.Job) (work.Command, error) { return s.sweep, nil }
	w.Handlers[work.Route{Module: "services", Name: "probe"}] = s.handle
	w.Parallelism = max(w.Parallelism, 3)
}

func (s *Service) sweep(ctx context.Context, tx *sql.Tx) error {
	now := s.Bus.Now()
	at := now.UnixMilli()
	stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
	if maskErr != nil {
		return maskErr
	}
	rows, err := tx.QueryContext(ctx, `SELECT space_id,id,next_at,boundary FROM service_records
 WHERE instr(?, '|'||space_id||'|')=0 AND (next_at BETWEEN 1 AND ? OR boundary BETWEEN 1 AND ?) ORDER BY next_at,id LIMIT 32`, stopped, at, at)
	if err != nil {
		return err
	}
	type item struct {
		space, id string
		due, edge int64
	}
	var due []item
	for rows.Next() {
		var d item
		if err := rows.Scan(&d.space, &d.id, &d.due, &d.edge); err != nil {
			rows.Close()
			return err
		}
		due = append(due, d)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range due {
		r, err := get(ctx, tx, d.space, d.id)
		if err != nil {
			return err
		}
		if d.edge > 0 && d.edge <= at {
			for _, v := range r.policy.Addresses {
				if err := s.advance(ctx, tx, d.space, r.policy, v.ID, nil, at, false); err != nil {
					return err
				}
			}
			if _, err = tx.ExecContext(ctx, "UPDATE service_records SET boundary=? WHERE space_id=? AND id=?", boundary(r.policy, at), d.space, d.id); err != nil {
				return err
			}
		}
		if !r.policy.Enabled || d.due == 0 || d.due > at {
			continue
		}
		id, err := s.Bus.Enqueue(ctx, tx, r.actor.Trace(d.id), work.Spec{Module: "services", Kind: "probe", Recovery: work.Retry}, now)
		if errors.Is(err, work.ErrFull) {
			break
		}
		if err != nil {
			return err
		}
		// Reserve one slot per service. Recover abandoned jobs after the lease
		// horizon, without replaying missed intervals.
		if _, err = tx.ExecContext(ctx, "UPDATE service_records SET job=?,next_at=? WHERE space_id=? AND id=?", id, now.Add(2*time.Minute).UnixMilli(), d.space, d.id); err != nil {
			return err
		}
	}
	return nil
}

func rejected(err error) bool {
	return errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) || errors.Is(err, work.ErrUnavailable)
}

func (s *Service) handle(ctx context.Context, j work.Job) (work.Command, error) {
	var x attempt
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		r, err := get(ctx, tx, j.Space, j.Target)
		if err != nil {
			return err
		}
		if r.job != j.ID || !r.policy.Enabled || r.actor.Member != j.Subject || r.actor.Principal != j.Actor {
			return access.ErrConflict
		}
		x, err = s.begin(ctx, tx, r.actor, r)
		return err
	})
	if rejected(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	items, err := s.collect(ctx, x)
	if rejected(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx) error {
		if err := s.validate(ctx, tx, x); err != nil {
			if rejected(err) {
				return nil
			}
			return err
		}
		next := s.Bus.Now().Add(time.Duration(x.policy.IntervalSeconds) * time.Second)
		if _, err := tx.ExecContext(ctx, "UPDATE service_records SET job='',next_at=? WHERE space_id=? AND id=? AND job=?", next.UnixMilli(), j.Space, j.Target, j.ID); err != nil {
			return err
		}
		return s.record(ctx, tx, j.Space, x.policy, items)
	}, nil
}
