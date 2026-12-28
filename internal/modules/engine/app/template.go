package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type templateProvider interface {
	TemplateResource(context.Context, *sql.Tx, access.Subject, contract.TemplateRequest) (contract.TemplateResource, error)
}

type templateSession struct {
	service        *Service
	ctx            context.Context
	tx             *sql.Tx
	actor          access.Subject
	source, target api.GraphRecord
	registry       *domain.Registry
	provider       templateProvider
	entries        []string
	checked        map[[2]string]contract.TemplateResource
}

func (s *Service) templateSession(ctx context.Context, tx *sql.Tx, a access.Subject, q api.GraphTemplateQuery) (*templateSession, error) {
	if q.Target.Preset || q.Source.ProjectID == q.Target.ProjectID || q.Source.ID == q.Target.ID {
		return nil, access.ErrInvalid
	}
	if s.CheckProject == nil {
		return nil, access.ErrDenied
	}
	x := &templateSession{service: s, ctx: ctx, tx: tx, actor: a}
	for i, p := range []api.GraphTemplatePoint{q.Source, q.Target} {
		if !runKey.MatchString(p.ID) || !runKey.MatchString(p.ProjectID) || p.Revision <= 0 || p.Latest < 0 {
			return nil, access.ErrInvalid
		}
		if err := s.CheckProject(ctx, tx, a, p.ProjectID, false); err != nil {
			return nil, err
		}
		if i == 1 {
			if err := s.Demand(ctx, tx, "engine.edit", contract.Scope(p.ID)); err != nil {
				return nil, err
			}
		}
		var v api.GraphRecord
		var err error
		if p.Preset {
			preset, err := s.readPreset(ctx, tx, a, api.FlowPresetRef{ProjectID: p.ProjectID, ID: p.ID, Revision: p.Revision}, false)
			if err != nil {
				return nil, err
			}
			v.ID, v.ProjectID, v.Revision, v.Draft = p.ID, p.ProjectID, p.Revision, preset.Draft
		} else {
			v, err = s.previewBase(ctx, tx, a, p.ID, p.Revision)
			if err != nil {
				return nil, err
			}
			if err = tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, v.ID).Scan(&v.ProjectID); err != nil {
				return nil, err
			}
		}
		if v.ProjectID != p.ProjectID {
			return nil, access.ErrDenied
		}
		if v.Latest != p.Latest {
			return nil, access.ErrConflict
		}
		if i == 0 {
			x.source = v
			for _, n := range v.Draft.Nodes {
				if n.Type == "engine.start" {
					x.entries = append(x.entries, n.ID)
				}
			}
		} else {
			x.target = v
			if _, err = s.settings(ctx, tx, a, v.Draft, ""); err != nil {
				return nil, err
			}
		}
	}
	registry, err := s.current(ctx, tx)
	if err != nil {
		return nil, err
	}
	x.registry = registry
	for _, step := range []string{"delivery.shell", "delivery.deploy"} {
		if handler, ok := s.handlers[versionKey{step, 1}].(templateProvider); ok {
			x.provider = handler
			break
		}
	}
	return x, nil
}

func (s *Service) TemplateEntries(ctx context.Context, q api.GraphTemplateQuery) ([]api.GraphTemplateEntry, error) {
	out := []api.GraphTemplateEntry{}
	err := s.LocalRead(ctx, "engine.templates.entries", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.templateSession(ctx, tx, a, q)
		if err != nil {
			return err
		}
		// Multiple entries frequently share one build profile, repository
		// lock or artifact. Verify it once in this list transaction. Preview
		// and append each perform independent, current authorization.
		x.checked = map[[2]string]contract.TemplateResource{}
		for i, entry := range x.entries {
			t := x.sketch(i+1, entry)
			x.options(t)
			out = append(out, t.info)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) TemplatePreview(ctx context.Context, in api.GraphTemplatePlan) (api.GraphTemplatePreview, error) {
	var out api.GraphTemplatePreview
	err := s.LocalRead(ctx, "engine.templates.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.templateSession(ctx, tx, a, in.Query)
		if err != nil {
			return err
		}
		out, err = x.preview(in)
		return err
	})
	if err != nil {
		return api.GraphTemplatePreview{}, err
	}
	return out, nil
}

func mergeTemplate(target api.GraphDraft, addition api.GraphDraft) api.GraphDraft {
	return api.GraphDraft{Nodes: slices.Concat(target.Nodes, addition.Nodes), Edges: slices.Concat(target.Edges, addition.Edges)}
}

func (x *templateSession) preview(in api.GraphTemplatePlan) (api.GraphTemplatePreview, error) {
	out := api.GraphTemplatePreview{Issues: []string{}, Changes: []string{}}
	if in.Entry < 1 || in.Entry > len(x.entries) || len(in.Bindings) > 1024 {
		return out, access.ErrInvalid
	}
	t := x.sketch(in.Entry, x.entries[in.Entry-1])
	if len(t.info.Issues) > 0 {
		out.Issues = t.info.Issues
		return out, nil
	}
	if err := x.rebind(t, in.Bindings, &out); err != nil {
		return out, err
	}
	if len(t.info.Issues) > 0 {
		out.Issues = t.info.Issues
		return out, nil
	}
	// The existing target can be an incomplete, editable draft. Only the new
	// independent entry must compile. The ordinary draft bounds still apply.
	if _, issues := x.service.compile(x.ctx, x.tx, x.actor, x.registry, t.graph); len(issues) > 0 {
		for _, issue := range issues {
			step := slices.IndexFunc(t.graph.Nodes, func(n api.GraphNode) bool { return n.ID == issue.Node }) + 1
			t.issue(step, "重新绑定的入口未通过预检，请检查产物类型、变量名称和步骤版本。")
		}
		out.Issues = t.info.Issues
		return out, nil
	}
	joined := mergeTemplate(x.target.Draft, t.graph)
	raw, err := json.Marshal(joined)
	if err != nil || len(raw) > 512*1024 || !safeDraft(joined) {
		out.Issues = append(out.Issues, "追加后的草稿超过大小限制或含不可保存的字段，请先整理画布。")
		return out, nil
	}
	if _, err = x.service.settings(x.ctx, x.tx, x.actor, joined, ""); err != nil {
		return out, err
	}
	stamps := []string{}
	for _, v := range t.slots {
		stamps = append(stamps, v.source.Stamp, v.target.Stamp)
	}
	out.Fragment = &t.graph
	body, err := json.Marshal([]any{x.actor, in, out, stamps})
	if err != nil {
		return api.GraphTemplatePreview{}, err
	}
	out.Digest = fmt.Sprintf("%x", sha256.Sum256(body))
	return out, nil
}

func (s *Service) TemplateAppend(ctx context.Context, in api.GraphTemplateApply) (api.GraphSummary, error) {
	var out api.GraphSummary
	err := s.Run(ctx, "engine.templates.append", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(in.Digest) != 64 {
			return access.ErrInvalid
		}
		x, err := s.templateSession(ctx, tx, a, in.Plan.Query)
		if err != nil {
			return err
		}
		p, err := x.preview(in.Plan)
		if err != nil {
			return err
		}
		if p.Fragment == nil || len(p.Issues) > 0 || p.Digest != in.Digest {
			return access.ErrConflict
		}
		// Rebuild from both revision-checked rows in this transaction. The
		// request cannot supply nodes, draft contents, names or trigger rules.
		save := api.SaveGraph{ID: x.target.ID, Name: x.target.Name, Revision: x.target.Revision, Draft: mergeTemplate(x.target.Draft, *p.Fragment)}
		if err = s.saveGraph(ctx, tx, a, save, "", &out); err != nil {
			return err
		}
		out.ProjectID = x.target.ProjectID
		return s.Bus.Audit(ctx, tx, a.Trace(out.ID), "engine.templates.append", "ok")
	})
	if err != nil {
		return api.GraphSummary{}, err
	}
	return out, nil
}
