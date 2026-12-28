package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type delivery struct {
	contract.Signal
	source string
	caller *access.Subject
	sample *contract.Sample
	parent string
	slot   int64
}

func (s *Service) logTrigger(ctx context.Context, tx *sql.Tx, space, graph, key string, l api.RuleLog) error {
	if !runKey.MatchString(l.Entry) {
		l.Entry = ""
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO engine_triggers(space_id,graph_id,entry,rule_id,revision,source,actor,at,reason,run_id,event_key)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, space, graph, l.Entry, l.RuleID, l.Revision, l.Source, l.Actor, s.Bus.Now().UnixMilli(), l.Reason, l.RunID, key)
	return err
}

// A rule revision fences delayed deliveries. Provider delivery IDs are
// deduplicated across disable/enable cycles and across changed revisions.
func eventKey(id, issuer, subject, source, key string) string {
	sum := sha256.Sum256([]byte(id + "\x00" + issuer + "\x00" + subject + "\x00" + source + "\x00" + key))
	return hex.EncodeToString(sum[:])
}

func (s *Service) deliver(ctx context.Context, tx *sql.Tx, d delivery) (api.RuleOutcome, error) {
	var empty api.RuleOutcome
	if err := s.Bus.RequireSpace(ctx, tx, d.Space); err != nil {
		return empty, err
	}
	if err := s.Bus.Require(ctx, tx, "engine"); err != nil {
		return empty, err
	}
	r, err := readRule(ctx, tx, d.Space, d.Rule.ID)
	if err != nil {
		return empty, err
	}
	v := r.Spec
	a := r.actor
	subject := ""
	if d.caller != nil {
		a = *d.caller
		subject = a.Member
		for _, point := range []string{"engine.invoke", "engine.run"} {
			if err := s.Background(ctx, tx, a, point, contract.Scope(v.GraphID)); err != nil {
				return empty, err
			}
		}
	}
	l := api.RuleLog{RuleID: r.ID, Revision: d.Rule.Revision, Source: d.source, Entry: v.Entry, Actor: a.Member}
	key := eventKey(r.ID, d.Issuer, subject, d.source, d.ID)
	finish := func(reason, run string) (api.RuleOutcome, error) {
		l.Reason, l.RunID = reason, run
		return api.RuleOutcome{Reason: reason, RunID: run}, s.logTrigger(ctx, tx, d.Space, v.GraphID, key, l)
	}
	if !r.Enabled {
		return finish("disabled", "")
	}
	if r.Revision != d.Rule.Revision {
		return finish("revision", "")
	}
	if v.Source != d.source || v.Issuer != d.Issuer {
		return finish("source", "")
	}
	if !runKey.MatchString(d.ID) {
		return finish("invalid", "")
	}
	now := s.Bus.Now().UnixMilli()
	if v.MaxAgeSeconds > 0 && (d.At < r.enabledAt || d.At > now || d.At < now-int64(v.MaxAgeSeconds)*1000) {
		return finish("age", "")
	}
	if d.source == "RESOURCE_EVENT" {
		if d.sample == nil || d.sample.Resource != v.Project || d.sample.Event != v.Event {
			return finish("resource", "")
		}
		if d.sample.Replay || d.sample.Retained || d.sample.Quality != "good" {
			return finish("quality", "")
		}
	}
	if d.source == "CRON" && (r.NextAt != d.slot || d.slot > now || d.slot == 0) {
		return finish("slot", "")
	}
	p, err := s.validateRule(ctx, tx, r.actor, v)
	if err != nil {
		if reason := rejection(err); reason != "" {
			return finish(reason, "")
		}
		return empty, err
	}
	if d.caller != nil && v.Project != (api.ProjectUse{}) {
		if err := s.Automation(ctx, tx, a, v.Project); err != nil {
			return finish("denied", "")
		}
	}
	parent, cause := "", ""
	if d.source == "UPSTREAM" || d.source == "FLOW_CALL" {
		previous, err := load(ctx, tx, d.Space, d.parent)
		if err != nil {
			return empty, err
		}
		if previous.GraphID != v.Upstream.ID || previous.Version != v.Upstream.Version ||
			d.source == "UPSTREAM" && (!domain.MatchesUpstream(v.Event, previous.Status) || previous.FinishedAt < r.enabledAt) ||
			d.source == "FLOW_CALL" && (previous.Status != "running" || previous.ActorRecord != a) {
			return finish("parent", "")
		}
		items, ok := previous.State.MappedArtifacts(v)
		if !ok {
			return finish("missing_output", "")
		}
		d.Inputs = append(d.Inputs, items...)
		parent, cause = previous.ID, previous.Cause
		for depth := 0; ; depth++ {
			if depth >= 12 || previous.GraphID == v.GraphID {
				return finish("cycle", "")
			}
			if previous.Parent == "" {
				break
			}
			previous, err = load(ctx, tx, d.Space, previous.Parent)
			if err != nil {
				return empty, err
			}
		}
	}
	input := append(slices.Clone(v.Inputs), d.Inputs...)
	normalized, err := s.entryValues(ctx, tx, a, p, v.Entry, d.source, input)
	if err == nil {
		err = s.checkProducts(ctx, tx, a, p, v.GraphID, v.Entry, normalized, parent, domain.ArtifactBindings(v))
	}
	if err != nil {
		if errors.Is(err, access.ErrInvalid) {
			return finish("input", "")
		}
		if why := rejection(err); why != "" {
			return finish(why, "")
		}
		return empty, err
	}
	var prior string
	err = tx.QueryRowContext(ctx, "SELECT run_id FROM engine_triggers WHERE space_id=? AND rule_id=? AND event_key=? AND reason='started'", d.Space, r.ID, key).Scan(&prior)
	if err == nil {
		x, err := load(ctx, tx, d.Space, prior)
		if err != nil {
			return empty, err
		}
		if x.InputDigest != domain.ValueDigest(normalized) || x.GraphID != v.GraphID || x.Version != v.Version || x.Entry != v.Entry || x.Parent != parent {
			return finish("key_conflict", "")
		}
		return finish("duplicate", prior)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return empty, err
	}
	if r.LastAt > 0 && now < r.LastAt+int64(v.CooldownSeconds)*1000 {
		return finish("cooldown", "")
	}
	run, err := s.start(ctx, tx, a, api.StartGraph{GraphRef: api.GraphRef{ID: v.GraphID, Version: v.Version}, Entry: v.Entry, Key: key, Inputs: input}, d.source, parent, cause)
	if err != nil {
		return empty, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE engine_rules SET last_at=? WHERE space_id=? AND id=?", now, d.Space, r.ID); err != nil {
		return empty, err
	}
	return finish("started", run.ID)
}

func (s *Service) Invoke(ctx context.Context, in api.RuleInvoke) (api.RuleOutcome, error) {
	var out api.RuleOutcome
	err := s.Run(ctx, "engine.invoke", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.deliver(ctx, tx, delivery{source: "API", caller: &a, Signal: contract.Signal{Space: a.Space, ID: in.Key, Rule: in.RuleRef, Inputs: in.Inputs}})
		return err
	})
	if err != nil {
		return api.RuleOutcome{}, err
	}
	return out, nil
}

// In-process ports are bound independently by the host. No HTTP request
// body can select a provider channel, actor, parent, event time or quality.
func (s *Service) ResourceEvent(ctx context.Context, tx *sql.Tx, v contract.Sample) (api.RuleOutcome, error) {
	return s.deliver(ctx, tx, delivery{source: "RESOURCE_EVENT", Signal: v.Signal, sample: &v})
}
func (s *Service) Webhook(ctx context.Context, tx *sql.Tx, v contract.Signal) (api.RuleOutcome, error) {
	return s.deliver(ctx, tx, delivery{source: "WEBHOOK", Signal: v})
}
func (s *Service) Application(ctx context.Context, tx *sql.Tx, v contract.Signal) (api.RuleOutcome, error) {
	return s.deliver(ctx, tx, delivery{source: "APP", Signal: v})
}
func (s *Service) Call(ctx context.Context, tx *sql.Tx, op Operation, ref api.RuleRef, inputs []api.GraphValue) (api.RuleOutcome, error) {
	var active bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engine_attempts WHERE space_id=? AND run_id=? AND job=? AND status='running')`,
		op.Actor.Space, op.Run.ID, op.Job.ID).Scan(&active)
	if err != nil {
		return api.RuleOutcome{}, err
	}
	if !active {
		return api.RuleOutcome{}, access.ErrDenied
	}
	return s.deliver(ctx, tx, delivery{source: "FLOW_CALL", parent: op.Run.ID, Signal: contract.Signal{Space: op.Actor.Space, ID: op.Job.ID, Rule: ref, Inputs: inputs}})
}

func (s *Service) clock(ctx context.Context, tx *sql.Tx) error {
	now := s.Bus.Now()
	stopped, maskErr := s.Bus.ScheduleExclusions(ctx, tx)
	if maskErr != nil {
		return maskErr
	}
	rows, err := tx.QueryContext(ctx, `SELECT space_id,id FROM engine_rules WHERE instr(?, '|'||space_id||'|')=0 AND (enabled=1 AND next_at BETWEEN 1 AND ?) ORDER BY next_at,id LIMIT 64`, stopped, now.UnixMilli())
	if err != nil {
		return err
	}
	var due [][2]string
	for rows.Next() {
		var pair [2]string
		if err = rows.Scan(&pair[0], &pair[1]); err != nil {
			rows.Close()
			return err
		}
		due = append(due, pair)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, pair := range due {
		r, err := readRule(ctx, tx, pair[0], pair[1])
		if err != nil {
			return err
		}
		next, err := domain.NextTick(r.Spec.Cron, r.Spec.Zone, now)
		if err != nil {
			return err
		}
		d := delivery{Signal: contract.Signal{Space: pair[0], ID: strconv.FormatInt(r.NextAt, 10), Rule: r.RuleRef}, source: "CRON", slot: r.NextAt}
		if now.UnixMilli()-r.NextAt < 60000 {
			if _, err := s.deliver(ctx, tx, d); err != nil {
				return err
			}
		} else {
			if err = s.logTrigger(ctx, tx, pair[0], r.Spec.GraphID, "", api.RuleLog{RuleID: r.ID, Revision: r.Revision, Entry: r.Spec.Entry, Actor: r.Member, Source: "CRON", Reason: "missed"}); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE engine_rules SET next_at=? WHERE space_id=? AND id=?", next, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return nil
}
