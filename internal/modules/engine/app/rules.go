package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type rule struct {
	api.GraphRule
	actor     access.Subject
	enabledAt int64
}

func readRule(ctx context.Context, tx *sql.Tx, space, id string) (rule, error) {
	r := rule{}
	var spec, actor []byte
	err := tx.QueryRowContext(ctx, `SELECT id,revision,spec,enabled,actor,next_at,last_at,enabled_at FROM engine_rules
 WHERE space_id=? AND id=?`, space, id).Scan(&r.ID, &r.Revision, &spec, &r.Enabled, &actor, &r.NextAt, &r.LastAt, &r.enabledAt)
	if err != nil {
		return r, checked(err)
	}
	if err = json.Unmarshal(spec, &r.Spec); err != nil {
		return r, err
	}
	if err = json.Unmarshal(actor, &r.actor); err != nil {
		return r, err
	}
	if r.actor.Space != space {
		return r, access.ErrDenied
	}
	r.Member = r.actor.Member
	return r, nil
}

func (s *Service) Rules(ctx context.Context, ref api.GraphRef) (api.GraphRules, error) {
	out := api.GraphRules{Rules: []api.GraphRule{}, History: []api.RuleLog{}}
	err := s.LocalRead(ctx, "engine.rules", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(ref.ID)); err != nil {
			return err
		}
		manage := s.Demand(ctx, tx, "engine.rules", contract.Scope(ref.ID)) == nil
		rows, err := tx.QueryContext(ctx, "SELECT id FROM engine_rules WHERE space_id=? AND graph_id=? ORDER BY id", a.Space, ref.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			r, err := readRule(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			if !manage {
				r.Spec.Inputs = []api.GraphValue{}
				r.Spec.Artifact, r.Spec.Artifacts = nil, nil
				r.Spec.Project = api.ProjectUse{}
				r.Spec.Issuer = ""
			}
			out.Rules = append(out.Rules, r.GraphRule)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		logs, err := tx.QueryContext(ctx, `SELECT rule_id,revision,entry,source,actor,at,reason,run_id FROM engine_triggers
   WHERE space_id=? AND graph_id=? ORDER BY seq DESC LIMIT 100`, a.Space, ref.ID)
		if err != nil {
			return err
		}
		defer logs.Close()
		for logs.Next() {
			var l api.RuleLog
			if err := logs.Scan(&l.RuleID, &l.Revision, &l.Entry, &l.Source, &l.Actor, &l.At, &l.Reason, &l.RunID); err != nil {
				return err
			}
			out.History = append(out.History, l)
		}
		return logs.Err()
	})
	if err != nil {
		return api.GraphRules{}, err
	}
	return out, nil
}

func rejection(err error) string {
	switch {
	case errors.Is(err, access.ErrDenied):
		return "denied"
	case errors.Is(err, access.ErrConflict):
		return "stale"
	case errors.Is(err, access.ErrInvalid), errors.Is(err, domain.ErrInput):
		return "invalid"
	case errors.Is(err, work.ErrUnavailable):
		return "unavailable"
	}
	return ""
}

func (s *Service) validateRule(ctx context.Context, tx *sql.Tx, a access.Subject, v api.RuleSpec) (api.GraphPlan, error) {
	var empty api.GraphPlan
	if !runKey.MatchString(v.GraphID) || !runKey.MatchString(v.Entry) || v.Version < 1 || v.CooldownSeconds < 0 || v.CooldownSeconds > 604800 {
		return empty, access.ErrInvalid
	}
	for _, point := range []string{"engine.rules", "engine.run"} {
		if err := s.Background(ctx, tx, a, point, contract.Scope(v.GraphID)); err != nil {
			return empty, err
		}
	}
	var parent api.GraphPlan
	expected := api.RuleSpec{GraphID: v.GraphID, Version: v.Version, Entry: v.Entry, Source: v.Source, CooldownSeconds: v.CooldownSeconds, Inputs: v.Inputs, Project: v.Project}
	switch v.Source {
	case "API":
	case "CRON":
		if _, err := domain.NextTick(v.Cron, v.Zone, s.Bus.Now()); err != nil {
			return empty, access.ErrInvalid
		}
		expected.Zone, expected.Cron = v.Zone, v.Cron
	case "UPSTREAM", "FLOW_CALL":
		if v.Upstream.ID == v.GraphID || v.Upstream.Version < 1 || !runKey.MatchString(v.Upstream.ID) {
			return empty, access.ErrInvalid
		}
		if err := s.Background(ctx, tx, a, "engine.read", contract.Scope(v.Upstream.ID)); err != nil {
			return empty, err
		}
		var err error
		parent, err = s.activePlan(ctx, tx, a.Space, v.Upstream)
		if err != nil {
			return empty, err
		}
		if v.Source == "UPSTREAM" {
			for _, binding := range domain.ArtifactBindings(v) {
				if !domain.ArtifactPort(parent, binding) {
					return empty, access.ErrInvalid
				}
			}
			expected.Event = v.Event
			expected.Artifact, expected.Artifacts = v.Artifact, v.Artifacts
		}
		expected.Upstream = v.Upstream
	case "RESOURCE_EVENT", "APP", "WEBHOOK":
		if !runKey.MatchString(v.Issuer) || v.MaxAgeSeconds < 1 || v.MaxAgeSeconds > 3600 {
			return empty, access.ErrInvalid
		}
		expected.Issuer, expected.MaxAgeSeconds = v.Issuer, v.MaxAgeSeconds
		if v.Source == "RESOURCE_EVENT" {
			if !slices.Contains([]string{"event", "sustained", "recovery"}, v.Event) || v.Project.Reference == "" {
				return empty, access.ErrInvalid
			}
			expected.Event = v.Event
		}
	default:
		return empty, access.ErrInvalid
	}
	if !reflect.DeepEqual(expected, v) {
		return empty, access.ErrInvalid
	}
	if v.Project != (api.ProjectUse{}) {
		if v.Project.Purpose != "AUTOMATE" || v.Project.Entry != v.Entry || v.Project.Reference == "" {
			return empty, access.ErrInvalid
		}
		if s.Automation == nil {
			return empty, work.ErrUnavailable
		}
		if err := s.Automation(ctx, tx, a, v.Project); err != nil {
			return empty, err
		}
		if v.Source == "RESOURCE_EVENT" {
			sub := v.Project
			sub.Purpose = "SUBSCRIBE"
			if err := s.Automation(ctx, tx, a, sub); err != nil {
				return empty, err
			}
		}
	}
	plan, err := s.activePlan(ctx, tx, a.Space, api.GraphRef{ID: v.GraphID, Version: v.Version})
	if err != nil {
		return empty, err
	}
	if err := domain.ValidateBinding(plan, v); err != nil || v.Source == "UPSTREAM" && !domain.CompatibleProducts(parent, plan, v) {
		return empty, access.ErrInvalid
	}
	if _, err := s.settings(ctx, tx, a, plan.Draft, v.Entry); err != nil {
		return empty, err
	}
	return plan, nil
}

func (s *Service) activePlan(ctx context.Context, tx *sql.Tx, space string, ref api.GraphRef) (api.GraphPlan, error) {
	p, err := s.version(ctx, tx, space, ref)
	if err != nil {
		return api.GraphPlan{}, err
	}
	if !p.Available {
		return api.GraphPlan{}, work.ErrUnavailable
	}
	var latest int64
	if err := tx.QueryRowContext(ctx, "SELECT latest FROM engine_graphs WHERE space_id=? AND id=?", space, ref.ID).Scan(&latest); err != nil {
		return api.GraphPlan{}, err
	}
	if latest != ref.Version {
		return api.GraphPlan{}, access.ErrConflict
	}
	return p.Plan, nil
}

func (s *Service) Trial(ctx context.Context, v api.RuleSpec) (api.RuleTrial, error) {
	var out api.RuleTrial
	err := s.Run(ctx, "engine.trial", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.rules", contract.Scope(v.GraphID)); err != nil {
			return err
		}
		p, err := s.validateRule(ctx, tx, a, v)
		if err == nil {
			_, err = s.entryValues(ctx, tx, a, p, v.Entry, v.Source, domain.TrialInputs(v))
		}
		if err != nil {
			out.Reason = rejection(err)
			if out.Reason != "" {
				return nil
			}
			return err
		}
		out.Allowed, out.Reason = true, "allowed"
		if v.Source == "CRON" {
			out.NextAt, err = domain.NextTick(v.Cron, v.Zone, s.Bus.Now())
		}
		return err
	})
	return out, err
}

type ruleDecision struct {
	Command     api.RuleChange
	Spec        api.RuleSpec
	PriorMember string
	Impact      api.RuleImpact
	Digest      string
	Downstream  []api.RuleRef
}

func (s *Service) inspectRule(ctx context.Context, tx *sql.Tx, a access.Subject, c api.RuleChange) (ruleDecision, error) {
	d := ruleDecision{Command: c, Spec: c.Spec, Impact: api.RuleImpact{Member: a.Member}}
	if c.ID == "" {
		if c.Action != "publish" || c.Revision != 0 {
			return d, access.ErrInvalid
		}
	} else {
		r, err := readRule(ctx, tx, a.Space, c.ID)
		if err != nil {
			return d, err
		}
		if err := s.Demand(ctx, tx, "engine.rules", contract.Scope(r.Spec.GraphID)); err != nil {
			return d, err
		}
		if c.Revision != r.Revision {
			return d, access.ErrConflict
		}
		d.PriorMember = r.Member
		d.Impact.Confirmation = r.Enabled || c.Action == "enable"
		switch c.Action {
		case "publish":
			if c.Spec.GraphID != r.Spec.GraphID {
				return d, access.ErrInvalid
			}
		case "enable", "disable":
			if len(c.Spec.Inputs) == 0 {
				c.Spec.Inputs = nil
			}
			if !reflect.DeepEqual(c.Spec, api.RuleSpec{}) || r.Enabled == (c.Action == "enable") {
				return d, access.ErrConflict
			}
			d.Spec = r.Spec
			if c.Action == "disable" {
				return d, nil
			}
		default:
			return d, access.ErrInvalid
		}
	}
	plan, err := s.validateRule(ctx, tx, a, d.Spec)
	if err != nil {
		return d, err
	}
	d.Digest = plan.Digest
	if c.Action != "enable" || d.Spec.Source == "API" {
		return d, nil
	}
	// Settled runs can emit UPSTREAM deliveries. Bind all applicable
	// enabled revisions without disclosing other graphs to this operator.
	d.Downstream, err = downstreamRules(ctx, tx, a.Space, d.Spec.GraphID, d.Spec.Version, "")
	if err != nil {
		return d, err
	}
	d.Impact.Verification = len(d.Downstream) > 0 || !domain.ComputationOnly(plan.Draft, d.Spec.Entry)
	return d, nil
}

func (s *Service) precheckRule(ctx context.Context, c api.RuleChange) (ruleDecision, error) {
	var out ruleDecision
	err := s.Run(ctx, "engine.rule_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.inspectRule(ctx, tx, a, c)
		return err
	})
	if err != nil {
		return ruleDecision{}, err
	}
	return out, nil
}

func (s *Service) RulePreview(ctx context.Context, c api.RuleChange) (api.RuleImpact, error) {
	d, err := s.precheckRule(ctx, c)
	return d.Impact, err
}

func (s *Service) RuleReview(ctx context.Context, in api.RuleReview) (api.Ticket, error) {
	preview, err := s.precheckRule(ctx, in.Change)
	if err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		d, err := s.inspectRule(ctx, tx, a, in.Change)
		if err == nil && !reflect.DeepEqual(preview, d) {
			return nil, access.ErrConflict
		}
		return d, err
	}
	if preview.Impact.Verification {
		return s.Confirm(ctx, in.Proof, "engine.rule", "", inspect)
	}
	return s.Acknowledge(ctx, "engine.rule", "", inspect)
}

func (s *Service) RuleApply(ctx context.Context, in api.RuleApply) (api.GraphRule, error) {
	var out api.GraphRule
	err := s.Run(ctx, "engine.rule", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c := in.Change
		if in.Preset != nil {
			if err := s.guardPresetRule(ctx, tx, a, in); err != nil {
				return err
			}
		}
		if in.Fanout {
			if err := s.guardFanoutRule(ctx, tx, a, c); err != nil {
				return err
			}
		}
		d, err := s.inspectRule(ctx, tx, a, c)
		if err != nil {
			return err
		}
		if c.ID != "" && in.RequestID != "" {
			return access.ErrInvalid
		}
		if d.Impact.Verification {
			err = s.Consume(ctx, tx, in.Token, "engine.rule", d)
		} else if d.Impact.Confirmation || in.Token != "" {
			err = s.ConsumeImpact(ctx, tx, in.Token, "engine.rule", d)
		}
		if err != nil {
			return err
		}
		out = api.GraphRule{RuleRef: api.RuleRef{ID: c.ID, Revision: c.Revision + 1}, Member: a.Member, Spec: d.Spec, Enabled: c.Action == "enable"}
		if out.ID == "" {
			out.ID, err = access.CreationID(a, "engine.rule_publish", in.RequestID)
			if err != nil {
				return err
			}
		}
		now := s.Bus.Now()
		if out.Enabled && d.Spec.Source == "CRON" {
			out.NextAt, err = domain.NextTick(d.Spec.Cron, d.Spec.Zone, now)
			if err != nil {
				return err
			}
		}
		spec, err := json.Marshal(d.Spec)
		if err != nil {
			return err
		}
		actor, err := json.Marshal(a)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `INSERT INTO engine_rules(space_id,id,graph_id,version,revision,source,upstream,upstream_version,spec,enabled,actor,next_at,last_at,enabled_at)
   VALUES(?,?,?,?,?,?,?,?,?,?,?,?,0,?) ON CONFLICT(space_id,id) DO UPDATE SET version=excluded.version,revision=excluded.revision,
   source=excluded.source,upstream=excluded.upstream,upstream_version=excluded.upstream_version,spec=excluded.spec,
   enabled=excluded.enabled,actor=excluded.actor,next_at=excluded.next_at,enabled_at=excluded.enabled_at
   WHERE excluded.revision>1 AND engine_rules.revision=excluded.revision-1`,
			a.Space, out.ID, d.Spec.GraphID, d.Spec.Version, out.Revision, d.Spec.Source, d.Spec.Upstream.ID, d.Spec.Upstream.Version, spec, out.Enabled, actor, out.NextAt, now.UnixMilli())
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return access.ErrConflict
		}
		live, err := readRule(ctx, tx, a.Space, out.ID)
		if err != nil {
			return err
		}
		out = live.GraphRule
		return s.Audit(ctx, tx, a, "engine.rule_"+c.Action, out.ID)
	})
	if err != nil {
		return api.GraphRule{}, err
	}
	return out, nil
}
