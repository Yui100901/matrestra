package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) registerRules(w *work.Worker) {
	w.Timers = append(w.Timers, work.Schedule{ID: "engine.cron", Spec: work.Spec{Module: "engine", Kind: "cron", Recovery: work.Retry}, Every: 10 * time.Second, Due: func(ctx context.Context, tx *sql.Tx, now time.Time) (bool, error) {
		var due bool
		stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
		if maskErr != nil {
			return false, maskErr
		}
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM engine_rules WHERE instr(?, '|'||space_id||'|')=0 AND (enabled=1 AND next_at BETWEEN 1 AND ?))", stopped, now.UnixMilli()).Scan(&due)
		return due, err
	}})
	w.Handlers[work.Route{Module: "engine", Name: "cron"}] = func(context.Context, work.Job) (work.Command, error) { return s.clock, nil }
	w.Handlers[work.Route{Module: "engine", Name: "upstream"}] = func(_ context.Context, j work.Job) (work.Command, error) {
		return func(ctx context.Context, tx *sql.Tx) error {
			var ref api.RuleRef
			err := tx.QueryRowContext(ctx, "SELECT rule_id,revision FROM engine_dispatch WHERE space_id=? AND job=?", j.Space, j.ID).Scan(&ref.ID, &ref.Revision)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			_, err = s.deliver(ctx, tx, delivery{source: "UPSTREAM", parent: j.Target, Signal: contract.Signal{Space: j.Space, Rule: ref, ID: j.Target}})
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "DELETE FROM engine_dispatch WHERE space_id=? AND job=?", j.Space, j.ID)
			return err
		}, nil
	}
}

// An empty status is used only for the pre-activation impact assessment.
func downstreamRules(ctx context.Context, tx *sql.Tx, space, graphID string, version int64, status string) ([]api.RuleRef, error) {
	var out []api.RuleRef
	rows, err := tx.QueryContext(ctx, `SELECT id,revision,coalesce(json_extract(CAST(spec AS TEXT),'$.event'),'') FROM engine_rules WHERE space_id=? AND enabled=1 AND source='UPSTREAM'
 AND upstream=? AND upstream_version=? ORDER BY id`, space, graphID, version)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ref api.RuleRef
		var event string
		if err := rows.Scan(&ref.ID, &ref.Revision, &event); err != nil {
			return nil, err
		}
		if status == "" || domain.MatchesUpstream(event, status) {
			out = append(out, ref)
		}
	}
	return out, rows.Err()
}

// Freeze the applicable rule revisions at completion, in the same transaction.
// A new rule never consumes a completion from before it was enabled.
func (s *Service) downstream(ctx context.Context, tx *sql.Tx, x *execution) error {
	refs, err := downstreamRules(ctx, tx, x.ActorRecord.Space, x.GraphID, x.Version, x.Status)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		id, err := s.Bus.Enqueue(ctx, tx, x.trace(), work.Spec{Module: "engine", Kind: "upstream", Recovery: work.Retry}, s.Bus.Now())
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO engine_dispatch(space_id,job,rule_id,revision) VALUES(?,?,?,?)", x.ActorRecord.Space, id, ref.ID, ref.Revision); err != nil {
			return err
		}
	}
	return nil
}

// External operations must pass their original rule and live actor checks
// again. A revoked rule cannot authorize a queued side effect.
func (s *Service) guardRule(ctx context.Context, tx *sql.Tx, x execution, plan api.GraphPlan) error {
	// Recheck file and set access on every attempt. The entry source was
	// admitted at launch. A manual retry has its own provenance checks.
	if err := s.checkEnvironment(ctx, tx, x.ActorRecord, x.GraphID, plan.Draft, x.Entry, ""); err != nil {
		return err
	}
	if _, err := s.settings(ctx, tx, x.ActorRecord, plan.Draft, x.Entry); err != nil {
		return err
	}
	if x.Source == retrySource || x.State.RetryOf != nil {
		return s.guardRetry(ctx, tx, x)
	}
	if x.State.Invocation != "" {
		return s.guardPinned(ctx, tx, x.ActorRecord, binding(x))
	}
	if x.Source == "MANUAL" {
		return nil
	}
	var ref api.RuleRef
	err := tx.QueryRowContext(ctx, "SELECT rule_id,revision FROM engine_triggers WHERE space_id=? AND run_id=? AND reason='started'", x.ActorRecord.Space, x.ID).Scan(&ref.ID, &ref.Revision)
	if err != nil {
		return checked(err)
	}
	r, err := readRule(ctx, tx, x.ActorRecord.Space, ref.ID)
	if err != nil {
		return err
	}
	if !r.Enabled || r.Revision != ref.Revision || r.Spec.Source != x.Source || r.Spec.GraphID != x.GraphID || r.Spec.Version != x.Version || r.Spec.Entry != x.Entry {
		return access.ErrDenied
	}
	if _, err := s.validateRule(ctx, tx, r.actor, r.Spec); err != nil {
		return err
	}
	if x.Source == "API" {
		if err := s.Background(ctx, tx, x.ActorRecord, "engine.invoke", contract.Scope(x.GraphID)); err != nil {
			return err
		}
		if r.Spec.Project != (api.ProjectUse{}) {
			return s.Automation(ctx, tx, x.ActorRecord, r.Spec.Project)
		}
	} else if r.actor != x.ActorRecord {
		return access.ErrDenied
	}
	return nil
}
