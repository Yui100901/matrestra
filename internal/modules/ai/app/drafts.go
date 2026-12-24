package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/draft"
	graph "github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The read-only port has no publication, trigger, save or execution method.
type Graphs interface {
	DraftContext(context.Context, *sql.Tx, access.Subject, string, int64) (api.GraphRecord, []api.StepSpec, error)
	PreviewDraft(context.Context, *sql.Tx, access.Subject, api.SaveGraph) (api.GraphPreview, error)
}

func validMode(in api.AssistantAsk) bool {
	switch in.Mode {
	case "chat":
		return len(in.Sources) == 0 && in.ContextRevision == "" && in.Plan == nil
	case "diagnosis":
		return len(in.Sources) > 0 && len(in.ContextRevision) == 64 && in.Plan == nil
	case "draft":
		p := in.Plan
		return p != nil && len(in.Sources) == 0 && in.ContextRevision == "" &&
			(p.Method == "template" || p.Method == "model" || p.Method == "combined") &&
			((p.GraphID == "" && p.GraphRevision == 0) || (nonce.MatchString(p.GraphID) && p.GraphRevision > 0))
	}
	return false
}

func (p *lease) offline() bool { return p.plan != nil && p.plan.Method == "template" }

func fingerprint(data any) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *Service) withDraftBasis(ctx context.Context, tx *sql.Tx, p lease) (lease, error) {
	if p.plan == nil {
		return p, nil
	}
	if s.Graphs == nil || s.Bus.Require(ctx, tx, "engine") != nil {
		return p, access.ErrDenied
	}
	id := p.plan.GraphID
	point := access.ObjectCheck{Point: "engine.create"}
	if id != "" {
		point = access.ObjectCheck{Point: "engine.read", Target: graph.Scope(id)}
	}
	grants, err := s.GrantStamp(ctx, tx, p.actor, point)
	if err != nil {
		return p, err
	}
	current, specs, err := s.Graphs.DraftContext(ctx, tx, p.actor, id, p.plan.GraphRevision)
	if err != nil {
		return p, err
	}
	generations := map[string]int64{}
	for _, step := range specs {
		switch step.Type {
		case "engine.start", "engine.end", "engine.parallel", "engine.join", "engine.wait", "delivery.shell", "delivery.deploy":
			if _, ok := generations[step.Provider]; !ok {
				generation, err := s.Bus.Generation(ctx, tx, step.Provider)
				if err != nil {
					return p, err
				}
				generations[step.Provider] = generation
			}
			p.specs = append(p.specs, step)
		}
	}
	// Neither the existing canvas nor the grant/reference details leave the host.
	p.basis, err = fingerprint([]any{"draft-v1", p.actor, p.stamp, p.plan, p.order, p.bindings, grants, current.GraphSummary, current.Draft, p.specs, generations})
	return p, err
}

func (p *lease) draftContext() (string, error) {
	v := draft.Infer(p.turn.Question)
	rules, _ := v.Checklist(nil)
	ctx := struct {
		Format       string                     `json:"format"`
		Steps        []api.StepSpec             `json:"steps"`
		Requirements []api.AssistantRequirement `json:"requirements"`
		Slots        []api.GraphPort            `json:"slots"`
		Seed         *api.GraphDraft            `json:"seed,omitempty"`
	}{Format: "GraphDraft {nodes:[{id,type,version,x,y,sources,parameters?,inputs?}],edges:[{from,to}]}. One engine.start named start with sources [MANUAL] and the exact required slots. Other sources []. Each input is {name,from,port}. No constants, overrides, repeats, arbitrary commands, calls or tools. Use supplied machine types only. Route primary from artifact, secondary from secondary. Finish at engine.end. Use parallel plus join for parallel branches.", Steps: p.specs, Requirements: rules}
	seed := draft.Template(v)
	ctx.Slots = seed.Nodes[0].Parameters
	if p.plan.Method == "combined" {
		ctx.Seed = &seed
	}
	b, err := json.Marshal(ctx)
	if err != nil || len(b) > 65536 {
		return "", access.ErrInvalid
	}
	return string(b), nil
}

func (s *Service) suggest(ctx context.Context, tx *sql.Tx, p *lease, raw string) error {
	v := draft.Infer(p.turn.Question)
	d := draft.Template(v)
	if !p.offline() {
		proposal, err := draft.Parse(raw)
		if err != nil {
			p.turn.State = "model_invalid"
			return nil
		}
		d = proposal
	}
	plan := *p.plan
	preview, err := s.Graphs.PreviewDraft(ctx, tx, p.actor, api.SaveGraph{ID: plan.GraphID, Revision: plan.GraphRevision, Draft: d})
	if err != nil {
		return err
	}
	report := draft.Review(v, d, preview)
	report.Plan = plan
	report.Grants, err = s.grantDiff(ctx, tx, plan, preview)
	if err != nil {
		return err
	}
	if report.Valid {
		p.turn.State = "draft_ready"
	} else {
		p.turn.State = "draft_blocked"
	}
	reportBytes, err := json.Marshal(report)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO ai_suggestions(space_id,turn_id,report,basis) VALUES(?,?,?,?)`, p.actor.Space, p.turn.ID, string(reportBytes), p.basis); err != nil {
		return err
	}
	p.turn.Suggestion = &report
	return nil
}

func (s *Service) grantDiff(ctx context.Context, tx *sql.Tx, plan api.AssistantPlan, preview api.GraphPreview) ([]api.AssistantGrant, error) {
	points := []string{}
	if plan.GraphID == "" {
		points = append(points, "engine.create")
	} else {
		points = append(points, "engine.edit")
	}
	if preview.Plan != nil {
		for _, spec := range preview.Plan.Steps {
			for _, p := range spec.Permissions {
				if !slices.Contains(points, p) {
					points = append(points, p)
				}
			}
		}
	}
	var diff []api.AssistantGrant
	for _, p := range points {
		item := api.AssistantGrant{Permission: p, State: "missing"}
		var err error
		switch p {
		case "engine.edit":
			err = s.Demand(ctx, tx, p, graph.Scope(plan.GraphID))
		default:
			err = s.Authority.Check(ctx, tx, p)
		}
		if err == nil {
			item.State = "granted"
		} else if !errors.Is(err, access.ErrDenied) {
			return nil, err
		} else if p != "engine.edit" {
			if _, err := s.ScopeFilter(ctx, tx, p); err == nil {
				item.State = "check_target"
			} else if !errors.Is(err, access.ErrDenied) {
				return nil, err
			}
		}
		diff = append(diff, item)
	}
	return diff, nil
}

func loadReport(ctx context.Context, tx *sql.Tx, space, id string) (api.AssistantDraft, string, error) {
	var report api.AssistantDraft
	var raw []byte
	var basis string
	err := tx.QueryRowContext(ctx, `SELECT report,basis FROM ai_suggestions WHERE space_id=? AND turn_id=?`, space, id).Scan(&raw, &basis)
	if err == nil {
		err = json.Unmarshal(raw, &report)
	}
	return report, basis, err
}

func (s *Service) presentDraft(ctx context.Context, tx *sql.Tx, a access.Subject, t *api.AssistantTurn) error {
	report, basis, err := loadReport(ctx, tx, a.Space, t.ID)
	if err != nil {
		return err
	}
	current, err := s.snapshot(ctx, tx, a, &report.Plan)
	if err != nil || current.basis != basis {
		t.State, t.Question, t.Attempts = "restricted", "", []api.AssistantAttempt{}
		return nil
	}
	t.Suggestion = &report
	return nil
}
