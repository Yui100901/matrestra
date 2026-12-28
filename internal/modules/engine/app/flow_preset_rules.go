package app

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Only portable, input-free UPSTREAM dependencies are eligible. Never copy
// a trigger principal, token, issuer, timer, invocation or enabled flag.
func (s *Service) copyPresetRules(ctx context.Context, tx *sql.Tx, a access.Subject, v api.SaveFlowPreset, d api.GraphRecord) ([]api.RuleSpec, error) {
	rules := []api.RuleSpec{}
	if len(v.Rules) == 0 {
		return rules, nil
	}
	if err := s.Demand(ctx, tx, "engine.rules", contract.Scope(d.ID)); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, ref := range v.Rules {
		if seen[ref.ID] || !runKey.MatchString(ref.ID) || ref.Revision < 1 {
			return nil, access.ErrInvalid
		}
		seen[ref.ID] = true
		current, err := readRule(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return nil, err
		}
		spec := current.Spec
		if spec.GraphID != d.ID || ref.Revision != current.Revision || spec.Version != d.Latest {
			return nil, access.ErrConflict
		}
		if spec.Source != "UPSTREAM" || len(spec.Inputs) > 0 || spec.Project != (api.ProjectUse{}) || !slices.Contains(v.Entries, spec.Entry) {
			return nil, access.ErrInvalid
		}
		plan, err := s.validateRule(ctx, tx, a, spec)
		if err != nil {
			return nil, err
		}
		if !samePublishedDraft(d.Draft, plan.Draft) {
			return nil, access.ErrConflict
		}
		var project string
		if err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, spec.Upstream.ID).Scan(&project); err != nil {
			return nil, checked(err)
		}
		if project != d.ProjectID {
			return nil, access.ErrDenied
		}
		spec.GraphID, spec.Version, spec.Inputs = "", 0, []api.GraphValue{}
		rules = append(rules, spec)
	}
	return rules, nil
}

func (s *Service) visiblePresetRules(ctx context.Context, tx *sql.Tx, p api.FlowPreset) []api.RuleSpec {
	rules := []api.RuleSpec{}
	if len(p.Rules) == 0 || s.Demand(ctx, tx, "engine.rules", contract.Scope(p.SourceID)) != nil {
		return rules
	}
	for _, rule := range p.Rules {
		if s.Demand(ctx, tx, "engine.read", contract.Scope(rule.Upstream.ID)) == nil {
			rules = append(rules, rule)
		}
	}
	return rules
}

// Appending may rename IDs and move nodes. Ignore only cosmetic changes and
// entry source choices. Target pins, parameter values and path order must
// still be identical when offering the separate disabled rule.
func comparableEntry(d api.GraphDraft, entry string) (api.GraphDraft, bool) {
	path, ok := selectTemplate(d, entry)
	if !ok {
		return api.GraphDraft{}, false
	}
	ids := map[string]string{}
	for i, n := range path.Nodes {
		ids[n.ID] = strconv.Itoa(i)
	}
	for i := range path.Nodes {
		n := &path.Nodes[i]
		n.ID, n.Label, n.X, n.Y, n.Sources = ids[n.ID], "", 0, 0, nil
		n.Inputs = slices.Clone(n.Inputs)
		for j, in := range n.Inputs {
			if in.From != "" {
				n.Inputs[j].From = ids[in.From]
			}
		}
	}
	for i, e := range path.Edges {
		path.Edges[i].From, path.Edges[i].To = ids[e.From], ids[e.To]
	}
	return path, true
}

func (s *Service) presetDependencies(ctx context.Context, tx *sql.Tx, a access.Subject, in api.FlowPresetRules) ([]api.RuleSpec, error) {
	out := []api.RuleSpec{}
	ref := in.Target
	if ref.Version < 1 || !runKey.MatchString(ref.ID) {
		return nil, access.ErrInvalid
	}
	for _, point := range []string{"engine.read", "engine.rules", "engine.run"} {
		if err := s.Demand(ctx, tx, point, contract.Scope(ref.ID)); err != nil {
			return nil, err
		}
	}
	p, err := s.readPreset(ctx, tx, a, in.Preset, false)
	if err != nil {
		return nil, err
	}
	var project string
	var published bool
	err = tx.QueryRowContext(ctx, `SELECT g.project_id,g.revision=v.revision FROM engine_graphs g
 JOIN engine_versions v ON v.space_id=g.space_id AND v.graph_id=g.id AND v.version=g.latest
 WHERE g.space_id=? AND g.id=?`, a.Space, ref.ID).Scan(&project, &published)
	if err != nil {
		return nil, checked(err)
	}
	if project != p.ProjectID {
		return nil, access.ErrDenied
	}
	if !published {
		return nil, access.ErrConflict
	}
	target, err := s.activePlan(ctx, tx, a.Space, ref)
	if err != nil {
		return nil, err
	}
	for _, rule := range s.visiblePresetRules(ctx, tx, p) {
		if rule.Upstream.ID == ref.ID {
			continue
		}
		var live bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engine_graphs WHERE space_id=? AND project_id=? AND id=? AND latest=?)`, a.Space, p.ProjectID, rule.Upstream.ID, rule.Upstream.Version).Scan(&live); err != nil {
			return nil, err
		}
		if !live {
			continue
		}
		left, ok := comparableEntry(p.Draft, rule.Entry)
		if !ok {
			continue
		}
		for _, n := range target.Draft.Nodes {
			if n.Type != "engine.start" || !slices.Contains(n.Sources, "UPSTREAM") {
				continue
			}
			right, ok := comparableEntry(target.Draft, n.ID)
			if !ok || !reflect.DeepEqual(left, right) {
				continue
			}
			v := rule
			v.GraphID, v.Version, v.Entry = ref.ID, ref.Version, n.ID
			if _, err := s.validateRule(ctx, tx, a, v); err != nil {
				continue
			}
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM engine_rules WHERE space_id=? AND graph_id=? AND version=?
 AND source='UPSTREAM' AND upstream=? AND upstream_version=? AND json_extract(CAST(spec AS TEXT),'$.entry')=?
 AND coalesce(json_extract(CAST(spec AS TEXT),'$.event'),'')=?)`, a.Space, ref.ID, ref.Version, v.Upstream.ID, v.Upstream.Version, n.ID, v.Event).Scan(&exists); err != nil {
				return nil, err
			}
			if !exists {
				out = append(out, v)
			}
		}
	}
	return out, nil
}

func (s *Service) FlowPresetRules(ctx context.Context, in api.FlowPresetRules) ([]api.RuleSpec, error) {
	var out []api.RuleSpec
	err := s.LocalRead(ctx, "engine.presets.rules", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.presetDependencies(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) guardPresetRule(ctx context.Context, tx *sql.Tx, a access.Subject, in api.RuleApply) error {
	c := in.Change
	if in.Fanout || c.Action != "publish" || c.Revision != 0 || c.ID != "" || c.Spec.Source != "UPSTREAM" {
		return access.ErrInvalid
	}
	options, err := s.presetDependencies(ctx, tx, a, api.FlowPresetRules{Preset: *in.Preset, Target: api.GraphRef{ID: c.Spec.GraphID, Version: c.Spec.Version}})
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(options, func(v api.RuleSpec) bool { return reflect.DeepEqual(v, c.Spec) }) {
		return access.ErrConflict
	}
	return nil
}
