package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type facts struct {
	Instance  instance
	Template  api.SceneTemplate
	Resources map[string]api.NodeDetail
}

func check(point string, target api.Scope) access.ObjectCheck {
	return access.ObjectCheck{Point: point, Target: target}
}
func projectChecks(project, point string) []access.ObjectCheck {
	sc := projects.Scope(project)
	return []access.ObjectCheck{check("projects.read", sc), check("scenes.read", sc), check(point, sc)}
}

func (s *Service) define(ctx context.Context, tx *sql.Tx, a access.Subject, t api.SceneTemplate) (string, error) {
	if !domain.Template(t) {
		return "", access.ErrInvalid
	}
	if err := s.workspace(ctx, tx, a.Space, t.ProjectID); err != nil {
		return "", err
	}
	checks := projectChecks(t.ProjectID, "scenes.define")
	if len(t.Roles) > 0 {
		if s.Type == nil {
			return "", work.ErrUnavailable
		}
		checks = append(checks, access.ObjectCheck{Point: "nodes.types"})
	}
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	if err != nil {
		return "", err
	}
	for _, r := range t.Roles {
		def, err := s.Type(ctx, tx, a.Space, api.TypeRef{ID: r.TypeID, Version: r.Capability})
		if err != nil {
			return "", err
		}
		if !domain.Compatible(r, def) {
			return "", access.ErrInvalid
		}
	}
	return stamp, nil
}

func use(v api.SceneInstance, b api.SceneBinding, r api.SceneRole, purpose, field string) api.ProjectUse {
	return api.ProjectUse{ProjectID: v.ProjectID, Environment: v.Environment, Reference: b.Reference, Target: b.Target, TargetRevision: b.TargetRevision, Capability: r.Capability, Entry: b.Entry, Purpose: purpose, Field: field}
}
func reference(v api.SceneInstance, b api.SceneBinding) api.Scope {
	return projects.Reference(v.ProjectID, v.Environment, b.Target, b.Reference)
}

func (s *Service) bind(ctx context.Context, tx *sql.Tx, a access.Subject, v api.SceneInstance) (facts, error) {
	var out facts
	if err := s.workspace(ctx, tx, a.Space, v.ProjectID); err != nil {
		return out, err
	}
	if err := s.Environment(ctx, tx, a.Space, v.ProjectID, v.Environment); err != nil {
		return out, err
	}
	checks := projectChecks(v.ProjectID, "scenes.bind")
	if _, err := s.GrantStamp(ctx, tx, a, checks...); err != nil {
		return out, err
	}
	t, err := template(ctx, tx, a.Space, v.TemplateID, v.TemplateVersion)
	if err != nil {
		return out, err
	}
	if !domain.Matches(t, v) {
		return out, invalidBinding
	}
	out.Resources = map[string]api.NodeDetail{}
	for _, b := range v.Bindings {
		if s.Node == nil {
			return out, work.ErrUnavailable
		}
		r, _ := domain.Role(t, b.Role)
		sc := nodes.Scope(api.Node{ID: b.Target, Kind: "device"})
		checks = append(checks, check("nodes.read", sc), check("catalog.read", sc), check("projects.inspect", reference(v, b)))
		for _, field := range r.Fields {
			if err := s.Use(ctx, tx, a, use(v, b, r, "READ", field)); err != nil {
				return out, err
			}
		}
		n, err := s.Node(ctx, tx, a.Space, b.Target)
		if err != nil {
			return out, err
		}
		if n.ID != b.Target || n.Revision != b.TargetRevision || n.Retired || !domain.Compatible(r, api.NodeType{ID: n.TypeID, Version: n.Version, Kind: n.Kind, Schema: n.Schema}) {
			return out, access.ErrConflict
		}
		out.Resources[b.Target] = n
	}
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	if err != nil {
		return out, err
	}
	out.Instance = instance{View: v, Actor: a, Stamp: stamp}
	out.Template = t
	return out, nil
}

func (s *Service) live(ctx context.Context, tx *sql.Tx, space, id string) (facts, error) {
	v, err := loadInstance(ctx, tx, space, id)
	if err != nil {
		return facts{}, err
	}
	if v.View.Disabled {
		return facts{}, access.ErrDenied
	}
	out, err := s.bind(ctx, tx, v.Actor, v.View)
	if err != nil {
		return facts{}, err
	}
	if v.Stamp != out.Instance.Stamp {
		return facts{}, access.ErrDenied
	}
	return out, nil
}

func action(n api.NodeDetail, key string) (api.ActionSpec, bool) {
	for _, spec := range n.Schema.Actions {
		if spec.Key == key && spec.Risk == "normal" {
			return spec, true
		}
	}
	return api.ActionSpec{}, false
}

func (s *Service) effectChecks(ctx context.Context, tx *sql.Tx, a access.Subject, f facts, e api.SceneEffect, source []api.FieldSpec, outputs []api.FieldSpec) ([]access.ObjectCheck, error) {
	v := f.Instance.View
	role, ok := domain.Role(f.Template, e.Role)
	if !ok {
		return nil, access.ErrInvalid
	}
	var checks []access.ObjectCheck
	for _, b := range v.Bindings {
		if b.Role != e.Role {
			continue
		}
		n := f.Resources[b.Target]
		spec, ok := action(n, e.Action)
		if !ok || !domain.Arguments(e.Inputs, source, spec.Inputs) {
			return nil, access.ErrInvalid
		}
		for _, out := range outputs {
			given, ok := domain.Field(spec.Outputs, out.Key)
			if !ok || given.Type != out.Type || given.Unit != out.Unit || out.Required && !given.Required {
				return nil, access.ErrInvalid
			}
		}
		for _, purpose := range []string{"CONTROL", "AUTOMATE"} {
			if err := s.Use(ctx, tx, a, use(v, b, role, purpose, "action."+e.Action)); err != nil {
				return nil, err
			}
		}
		sc := nodes.Scope(n.Node)
		ref := reference(v, b)
		checks = append(checks, check("catalog.read", sc), check("nodes.read", sc), check("actions.read", sc), check("actions.run", sc), check("projects.control", ref), check("projects.automate", ref))
	}
	return checks, nil
}

func (s *Service) publish(ctx context.Context, tx *sql.Tx, a access.Subject, f facts, o api.SceneOperation) (operation, error) {
	var empty operation
	v := f.Instance.View
	sc := contract.Scope(v)
	checks := []access.ObjectCheck{check("projects.read", projects.Scope(v.ProjectID)), check("scenes.read", sc), check("scenes.publish", sc), check("scenes.automate", sc)}
	if _, err := s.GrantStamp(ctx, tx, a, checks...); err != nil {
		return empty, err
	}
	// A binding may have changed since the publisher opened the editor.
	// Report that only after checking access to the current instance.
	if o.BindingRevision > 0 && o.BindingRevision < v.Revision {
		return empty, access.ErrConflict
	}
	switch domain.CheckOperation(f.Template, v, o) {
	case domain.ValidOperation:
	case domain.InvalidInputs:
		return empty, invalidInputs
	case domain.InvalidOutputs:
		return empty, invalidOutputs
	case domain.MissingFlowTarget:
		return empty, missingFlowTarget
	default:
		return empty, access.ErrInvalid
	}
	var plan api.GraphPlan
	var version string
	if o.Kind == "flow" {
		if s.Graphs == nil {
			return empty, work.ErrUnavailable
		}
		var err error
		plan, version, err = s.Graphs.PinnedPlan(ctx, tx, a, api.GraphRef{ID: o.GraphID, Version: o.GraphVersion})
		if err != nil {
			return empty, err
		}
		if !domain.Graph(o, plan) {
			return empty, invalidGraph
		}
		version += "." + plan.Digest
	}
	var count int64
	for _, e := range o.Effects {
		r, _ := domain.Role(f.Template, e.Role)
		count += r.Count
		source, outputs := o.Inputs, o.Outputs
		if o.Kind == "flow" {
			values, ok := domain.EndFields(o, plan, e.End)
			if !ok {
				return empty, access.ErrInvalid
			}
			source, outputs = values, nil
		}
		extra, err := s.effectChecks(ctx, tx, a, f, e, source, outputs)
		if err != nil {
			return empty, err
		}
		checks = append(checks, extra...)
	}
	if count > 1 {
		checks = append(checks, access.ObjectCheck{Point: "batches.read"}, access.ObjectCheck{Point: "batches.run"})
	}
	if count+int64(len(o.Children)) > o.MaxExpanded {
		return empty, access.ErrInvalid
	}
	if o.Trigger != nil {
		if s.EventCursor == nil {
			return empty, work.ErrUnavailable
		}
		role, _ := domain.Role(f.Template, o.Trigger.Role)
		for _, b := range v.Bindings {
			if b.Role != role.Key {
				continue
			}
			for _, purpose := range []string{"SUBSCRIBE", "AUTOMATE"} {
				if err := s.Use(ctx, tx, a, use(v, b, role, purpose, o.Trigger.Field)); err != nil {
					return empty, err
				}
			}
			ref := reference(v, b)
			sc := nodes.Scope(f.Resources[b.Target].Node)
			data := "telemetry.read"
			if strings.HasPrefix(o.Trigger.Field, "event.") {
				data = "telemetry.events"
			}
			checks = append(checks, check("projects.subscribe", ref), check("projects.automate", ref), check("catalog.read", sc), check("events.read", sc), check("events.subscribe", sc), check(data, sc))
		}
	}
	for _, c := range o.Children {
		if c.Operation.InstanceID == o.Ref.InstanceID && c.Operation.Key == o.Ref.Key {
			return empty, access.ErrConflict
		}
		child, err := loadOperation(ctx, tx, a.Space, c.Operation)
		if err != nil {
			return empty, err
		}
		target, err := loadInstance(ctx, tx, a.Space, c.Operation.InstanceID)
		if err != nil {
			return empty, err
		}
		if child.View.Disabled || target.View.Disabled || target.View.Revision != child.View.BindingRevision || child.View.Source != "FLOW_CALL" || child.View.CallerProject != v.ProjectID {
			return empty, access.ErrDenied
		}
		cs := contract.Scope(target.View)
		checks = append(checks, check("projects.read", projects.Scope(target.View.ProjectID)), check("scenes.run", cs), check("scenes.automate", cs))
		values, ok := domain.EndFields(o, plan, c.End)
		if !ok || !domain.Arguments(c.Inputs, values, child.View.Inputs) || child.View.TimeoutSeconds > o.TimeoutSeconds {
			return empty, access.ErrInvalid
		}
	}
	stamp, err := s.GrantStamp(ctx, tx, a, checks...)
	if err != nil {
		return empty, err
	}
	return operation{View: o, Actor: a, Stamp: stamp + "." + version + "." + f.Instance.Stamp}, nil
}
