package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Incomplete and currently unavailable steps remain editable. Enforce size
// and obvious plaintext safeguards even when the graph cannot be compiled.
func safeDraft(d api.GraphDraft) bool {
	if len(d.Nodes) > 256 || len(d.Edges) > 1024 {
		return false
	}
	for _, edge := range d.Edges {
		if !domain.Text(edge.When, 80) {
			return false
		}
	}
	for _, n := range d.Nodes {
		if !domain.ValidEnvironmentSources(n) || !domain.Text(n.Label, 120) || len(n.Inputs) > 32 || len(n.Parameters) > 32 || len(n.Outputs) > 32 {
			return false
		}
		for _, p := range slices.Concat(n.Parameters, n.Outputs) {
			if !domain.SafePort(p) || !domain.Text(p.Label, 100) || p.Default != nil && !domain.ValidValue(p, *p.Default) {
				return false
			}
			for _, v := range p.Options {
				if !domain.Text(v, 128) {
					return false
				}
			}
		}
		for _, in := range n.Inputs {
			if in.Value != nil && (!domain.Text(*in.Value, 1024) ||
				!domain.SafePort(api.GraphPort{Name: in.Name}) && !domain.ValidValue(api.GraphPort{Name: in.Name, Kind: "credential"}, *in.Value)) {
				return false
			}
		}
	}
	return true
}
func (s *Service) Save(ctx context.Context, in api.SaveGraph) (api.GraphSummary, error) {
	var out api.GraphSummary
	err := s.Run(ctx, "engine.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return s.saveGraph(ctx, tx, a, in, "", &out)
	})
	if err != nil {
		return api.GraphSummary{}, err
	}
	return out, nil
}

// saveGraph is the only graph draft writer. Host commands sharing a transaction
// use the same validation, object demand and compare-and-swap as manual edits.
func (s *Service) saveGraph(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SaveGraph, cause string, out *api.GraphSummary) error {
	if !domain.Text(in.Name, 100) || strings.TrimSpace(in.Name) == "" || !safeDraft(in.Draft) {
		return access.ErrInvalid
	}
	raw, err := json.Marshal(in.Draft)
	if err != nil || len(raw) > 512*1024 {
		return access.ErrInvalid
	}
	*out = api.GraphSummary{Name: strings.TrimSpace(in.Name), ID: in.ID, Revision: in.Revision + 1}
	if in.ID == "" {
		if in.Revision != 0 {
			return access.ErrInvalid
		}
		if err := s.Check(ctx, tx, "engine.create"); err != nil {
			return err
		}
		if in.ProjectID != "" {
			if s.CheckProject == nil {
				return access.ErrDenied
			}
			if err := s.CheckProject(ctx, tx, a, in.ProjectID, true); err != nil {
				return err
			}
			out.ProjectID = in.ProjectID
		}
		// A lost reply must not turn one create into another draft. The
		// caller still needs current create authority on every attempt.
		out.ID, err = access.CreationID(a, "engine.create", in.RequestID)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO engine_graphs(space_id,id,name,revision,draft,project_id)
 VALUES(?,?,?,1,?,?) ON CONFLICT(space_id,id) DO NOTHING RETURNING id`, a.Space, out.ID, out.Name, raw, out.ProjectID).Scan(&out.ID)
		if err == sql.ErrNoRows {
			return access.ErrConflict
		}
	} else {
		if in.RequestID != "" || in.ProjectID != "" {
			return access.ErrInvalid
		}
		if err := s.Demand(ctx, tx, "engine.edit", contract.Scope(in.ID)); err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `UPDATE engine_graphs SET
    before_review=CASE WHEN ?='' THEN NULL ELSE draft END,review_operation=?,
    name=?,draft=?,revision=revision+1
    WHERE space_id=? AND id=? AND revision=? RETURNING latest`, cause, cause, out.Name, raw, a.Space, in.ID, in.Revision).Scan(&out.Latest)
		if err == sql.ErrNoRows {
			return access.ErrConflict
		}
	}
	if err != nil {
		return err
	}
	if err := s.checkEnvironment(ctx, tx, a, out.ID, in.Draft, "", ""); err != nil {
		*out = api.GraphSummary{}
		return err
	}
	if _, err := s.settings(ctx, tx, a, in.Draft, ""); err != nil {
		*out = api.GraphSummary{}
		return err
	}
	trace := a.Trace(out.ID + "." + strconv.FormatInt(out.Revision, 10))
	if cause != "" {
		trace.Cause = cause
	}
	return s.Bus.Audit(ctx, tx, trace, "engine.save", "ok")
}

// DraftContext resolves the same read permissions and optimistic revision
// as Preview for host adapters working in an existing transaction.
func (s *Service) DraftContext(ctx context.Context, tx *sql.Tx, a access.Subject, id string, revision int64) (api.GraphRecord, []api.StepSpec, error) {
	d, err := s.previewBase(ctx, tx, a, id, revision)
	if err != nil {
		return api.GraphRecord{}, nil, err
	}
	r, err := s.current(ctx, tx)
	if err != nil {
		return api.GraphRecord{}, nil, err
	}
	return d, r.Catalog(), nil
}

func (s *Service) previewBase(ctx context.Context, tx *sql.Tx, a access.Subject, id string, revision int64) (api.GraphRecord, error) {
	var d api.GraphRecord
	if id == "" {
		if err := s.Check(ctx, tx, "engine.create"); err != nil {
			return d, err
		}
	} else {
		if err := s.Demand(ctx, tx, "engine.read", contract.Scope(id)); err != nil {
			return d, err
		}
		var err error
		d, err = draft(ctx, tx, a.Space, id)
		if err != nil {
			return api.GraphRecord{}, err
		}
		if d.Revision != revision {
			return api.GraphRecord{}, access.ErrConflict
		}
	}
	return d, nil
}

func (s *Service) Preview(ctx context.Context, in api.SaveGraph) (api.GraphPreview, error) {
	var out api.GraphPreview
	err := s.Run(ctx, "engine.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.PreviewDraft(ctx, tx, a, in)
		return err
	})
	return out, err
}

// PreviewDraft is read-only and does not persist a candidate graph.
func (s *Service) PreviewDraft(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SaveGraph) (api.GraphPreview, error) {
	var out api.GraphPreview
	if in.RequestID != "" || in.ProjectID != "" {
		return out, access.ErrInvalid
	}
	if _, err := s.previewBase(ctx, tx, a, in.ID, in.Revision); err != nil {
		return out, err
	}
	r, err := s.current(ctx, tx)
	if err != nil {
		return out, err
	}
	plan, issues := s.compile(ctx, tx, a, r, in.Draft)
	out.Issues = issues
	if len(issues) == 0 {
		if err := s.checkEnvironment(ctx, tx, a, in.ID, plan.Draft, "", ""); err != nil {
			return api.GraphPreview{}, err
		}
		if _, err := s.settings(ctx, tx, a, plan.Draft, ""); err != nil {
			return api.GraphPreview{}, err
		}
		out.Plan = &plan
	}
	return out, nil
}

// Publish never accepts a client plan. A preview of an edited but unsaved
// canvas cannot be used to publish a different stored revision.
func (s *Service) Publish(ctx context.Context, in api.PublishGraph) (api.GraphVersion, error) {
	var v api.GraphVersion
	err := s.Run(ctx, "engine.publish", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "engine.publish", contract.Scope(in.ID)); err != nil {
			return err
		}
		d, err := draft(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		if d.Revision != in.Revision {
			return access.ErrConflict
		}
		r, err := s.current(ctx, tx)
		if err != nil {
			return err
		}
		plan, issues := s.compile(ctx, tx, a, r, d.Draft)
		if len(issues) > 0 {
			return access.ErrInvalid
		}
		if err := s.checkEnvironment(ctx, tx, a, in.ID, plan.Draft, "", ""); err != nil {
			return err
		}
		if plan.Digest != in.Digest {
			return access.ErrConflict
		}
		if _, err := s.settings(ctx, tx, a, plan.Draft, ""); err != nil {
			return err
		}
		if d.Latest > 0 {
			var last int64
			if err := tx.QueryRowContext(ctx, "SELECT revision FROM engine_versions WHERE space_id=? AND graph_id=? AND version=?", a.Space, in.ID, d.Latest).Scan(&last); err != nil {
				return err
			}
			if last == d.Revision {
				return access.ErrConflict
			}
		}
		raw, err := json.Marshal(plan)
		if err != nil {
			return err
		}
		v = api.GraphVersion{Version: d.Latest + 1, Name: d.Name, Revision: d.Revision, Author: a.Member, PublishedAt: s.Bus.Now().UnixMilli(), Digest: plan.Digest}
		if _, err := tx.ExecContext(ctx, `INSERT INTO engine_versions(space_id,graph_id,version,name,revision,digest,plan,author,published_at)
   VALUES(?,?,?,?,?,?,?,?,?)`, a.Space, d.ID, v.Version, v.Name, v.Revision, v.Digest, raw, v.Author, v.PublishedAt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE engine_graphs SET before_review=NULL,review_operation='',latest=? WHERE space_id=? AND id=?", v.Version, a.Space, d.ID); err != nil {
			return err
		}
		if err := indexSettings(ctx, tx, a.Space, d.ID, v.Version, plan.Draft); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "engine.publish", d.ID+"."+strconv.FormatInt(v.Version, 10))
	})
	return v, err
}
