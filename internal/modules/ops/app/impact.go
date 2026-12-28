package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Changing a manual plan also invalidates its revision for outstanding
// work. Older unresolved runs still block a newly scheduled plan.
func (s *Service) affected(ctx context.Context, tx *sql.Tx, a access.Subject, d api.OpsDefinition) ([]api.OpsAffectedRun, error) {
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM ops_runs
 WHERE space_id=? AND member=? AND plan_id=? AND status<>'success' ORDER BY id`, a.Space, a.Member, d.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.OpsAffectedRun
	for rows.Next() {
		r, err := read[run](rows)
		if err != nil {
			return nil, err
		}
		plan := r.Frozen.Change.Definition
		if r.Summary.Stopped > 0 {
			continue
		}
		overlap := d.Cron != "" && (r.Summary.Status == "running" || r.Summary.Status == "paused" || r.Summary.Status == "review")
		if plan.OpsRef != d.OpsRef && !overlap {
			continue
		}
		v := api.OpsAffectedRun{OpsRef: r.Summary.OpsRef, Name: r.Summary.Name, PlanRevision: plan.Revision, Status: r.Summary.Status}
		for _, item := range r.Results {
			if item.Status == "inflight" || domain.Eligible(item, false) || domain.Eligible(item, true) || overlap && item.Status == "unknown" {
				v.Nodes = append(v.Nodes, item.Node)
			}
		}
		if len(v.Nodes) > 0 {
			if !visible(allow, plan) {
				return nil, access.ErrDenied
			}
			out = append(out, v)
		}
	}
	return out, rows.Err()
}

// Decide from the persisted operation, including the prior schedule and
// original run. A retry cannot become a read by changing the submitted form.
func (p confirmation) direct() bool {
	ch := p.Frozen.Change
	return ch.Action == "save" && p.Previous == nil && ch.Definition.Cron == "" && len(p.Affected) == 0 ||
		ch.Action == "run" && ch.Definition.Kind == "read"
}

func (p confirmation) requiresProof() bool {
	ch := p.Frozen.Change
	return (ch.Action == "run" || ch.Action == "retry" || ch.Action == "resume") &&
		(ch.Definition.Kind == "restart" || ch.Definition.Kind == "offline")
}

func (p confirmation) preview() api.OpsPreview {
	f := p.Frozen
	ch := f.Change
	out := api.OpsPreview{ID: p.ID, Action: ch.Action, FileSource: ch.FileSource, Definition: ch.Definition, Excluded: p.Excluded, Affected: p.Affected, PlanRevision: p.PlanRevision,
		ExpiresAt: p.Expires, Previous: p.Previous, Replacement: p.Replacement, RequiresConfirmation: !p.direct(), RequiresProof: p.requiresProof()}
	if ch.Run.ID != "" {
		out.Run, out.Outcome, out.Evidence = &ch.Run, ch.Outcome, ch.Evidence
	}
	// The worker still needs the entire fixed snapshot. Project only the
	// affected hosts into the current view and never serialize SSH bindings.
	for i, target := range f.Targets {
		if out.Run != nil && !slices.Contains(p.Selected, target.Node) {
			continue
		}
		if ch.Action != "retire" {
			target.SSHUser = f.Hosts[i].Binding.User
		}
		out.Targets = append(out.Targets, target)
	}
	return out
}

func (s *Service) Review(ctx context.Context, in api.OpsReview) (api.Ticket, error) {
	var high bool
	err := s.Run(ctx, "ops.review", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.ticket(ctx, tx, a, in.ID)
		high = p.requiresProof()
		return err
	})
	if err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		p, err := s.ticket(ctx, tx, a, in.ID)
		if err == nil && p.requiresProof() != high {
			return nil, access.ErrConflict
		}
		return p, err
	}
	if high {
		return s.Confirm(ctx, in.Proof, "ops.apply", "", inspect)
	}
	return s.Acknowledge(ctx, "ops.apply", "", inspect)
}
