package app

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Exposure re-resolves the original binder, publisher and delegator. A caller
// still needs its own live project and instance rights in Required.
func (s *Service) Exposure(ctx context.Context, tx *sql.Tx, a access.Subject, in contract.Selection) (contract.Exposure, error) {
	s = s.checking(tx)
	var out contract.Exposure
	project := check("projects.read", projects.Scope(in.Project))
	if _, err := s.GrantStamp(ctx, tx, a, project); err != nil {
		return out, err
	}
	f, err := s.live(ctx, tx, a.Space, in.Instance)
	if err != nil {
		return out, exposed(err)
	}
	v := f.Instance.View
	if v.ProjectID != in.Project || v.Revision != in.Revision {
		return out, access.ErrConflict
	}
	sc := contract.Scope(v)
	out.Instance = v
	out.Required = []access.ObjectCheck{project, check("scenes.read", sc)}
	if len(in.Operations) > 0 {
		out.Required = append(out.Required, check("scenes.run", sc))
	}
	read, stream := false, false
	for _, item := range in.Fields {
		if item.Subscribe {
			stream = true
		} else {
			read = true
		}
	}
	if read {
		out.Required = append(out.Required, check("scenes.observe", sc))
	}
	if stream {
		out.Required = append(out.Required, check("scenes.subscribe", sc))
	}
	checks := append(slices.Clone(out.Required), check("scenes.share", sc))
	if _, err := s.GrantStamp(ctx, tx, a, checks...); err != nil {
		return out, err
	}
	var match *selection
	var resolved bound
	for _, ref := range in.Operations {
		if ref.InstanceID != v.ID {
			return out, access.ErrDenied
		}
		o, err := loadOperation(ctx, tx, a.Space, ref)
		if err != nil {
			return out, err
		}
		if o.View.Source != "APP" || o.View.Disabled {
			return out, access.ErrDenied
		}
		b, err := s.boundOperation(ctx, tx, o, f)
		if err != nil {
			return out, exposed(err)
		}
		if v := selected(ctx, tx, ref); v != nil {
			match, resolved = v, b
		}
		out.Operations = append(out.Operations, o.View)
	}
	for _, item := range in.Fields {
		role, ok := domain.Role(f.Template, item.Role)
		event := strings.HasPrefix(item.Name, "event.")
		if !ok || !slices.Contains(role.Fields, item.Name) || !(strings.HasPrefix(item.Name, "property.") || item.Subscribe && event) {
			return out, access.ErrDenied
		}
		index := 0
		for _, b := range v.Bindings {
			if b.Role != role.Key {
				continue
			}
			index++
			n := f.Resources[b.Target]
			if item.Subscribe && !event && !slices.ContainsFunc(n.Schema.Properties, func(field api.FieldSpec) bool {
				return "property."+field.Key == item.Name && (field.Type == "integer" || field.Type == "number")
			}) {
				return out, access.ErrDenied
			}
			target := nodes.Scope(n.Node)
			data := "telemetry.read"
			if event {
				data = "telemetry.events"
			}
			purpose := "READ"
			checks = append(checks, check("catalog.read", target), check("nodes.read", target), check(data, target), check("projects.inspect", reference(v, b)))
			if item.Subscribe {
				purpose = "SUBSCRIBE"
				checks = append(checks, check("projects.subscribe", reference(v, b)), check("events.read", target), check("events.subscribe", target))
			}
			if err := s.Use(ctx, tx, a, use(v, b, role, purpose, item.Name)); err != nil {
				return out, exposed(err)
			}
			out.Sources = append(out.Sources, contract.Source{Field: item, Index: index, Node: n.Node})
		}
	}
	out.Stamp, err = s.GrantStamp(ctx, tx, a, checks...)
	if err == nil && match != nil {
		match.space, match.resolved = a.Space, resolved
	}
	return out, err
}
