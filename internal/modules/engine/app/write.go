package app

import (
	"context"
	"crypto/rand"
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
	for _, n := range d.Nodes {
		if !domain.Text(n.Label, 120) || len(n.Inputs) > 32 || len(n.Parameters) > 32 || len(n.Outputs) > 32 {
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
		if !domain.Text(in.Name, 100) || strings.TrimSpace(in.Name) == "" || !safeDraft(in.Draft) {
			return access.ErrInvalid
		}
		raw, err := json.Marshal(in.Draft)
		if err != nil || len(raw) > 512*1024 {
			return access.ErrInvalid
		}
		out = api.GraphSummary{Name: strings.TrimSpace(in.Name), ID: in.ID, Revision: in.Revision + 1}
		if in.ID == "" {
			if in.Revision != 0 {
				return access.ErrInvalid
			}
			if err := s.Check(ctx, tx, "engine.create"); err != nil {
				return err
			}
			out.ID = rand.Text()
			_, err = tx.ExecContext(ctx, "INSERT INTO engine_graphs(space_id,id,name,revision,draft) VALUES(?,?,?,1,?)", a.Space, out.ID, out.Name, raw)
		} else {
			if err := s.Demand(ctx, tx, "engine.edit", contract.Scope(in.ID)); err != nil {
				return err
			}
			err = tx.QueryRowContext(ctx, `UPDATE engine_graphs SET name=?,draft=?,revision=revision+1
    WHERE space_id=? AND id=? AND revision=? RETURNING latest`, out.Name, raw, a.Space, in.ID, in.Revision).Scan(&out.Latest)
			if err == sql.ErrNoRows {
				return access.ErrConflict
			}
		}
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "engine.save", out.ID+"."+strconv.FormatInt(out.Revision, 10))
	})
	return out, err
}

func (s *Service) Preview(ctx context.Context, in api.SaveGraph) (api.GraphPreview, error) {
	var out api.GraphPreview
	err := s.Run(ctx, "engine.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.ID == "" {
			if err := s.Check(ctx, tx, "engine.create"); err != nil {
				return err
			}
		} else {
			if err := s.Demand(ctx, tx, "engine.read", contract.Scope(in.ID)); err != nil {
				return err
			}
			d, err := draft(ctx, tx, a.Space, in.ID)
			if err != nil {
				return err
			}
			if d.Revision != in.Revision {
				return access.ErrConflict
			}
		}
		r, err := s.current(ctx, tx)
		if err != nil {
			return err
		}
		plan, issues := r.Compile(in.Draft)
		out.Issues = issues
		if len(issues) == 0 {
			out.Plan = &plan
		}
		return nil
	})
	return out, err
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
		plan, issues := r.Compile(d.Draft)
		if len(issues) > 0 {
			return access.ErrInvalid
		}
		if plan.Digest != in.Digest {
			return access.ErrConflict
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
		if _, err := tx.ExecContext(ctx, "UPDATE engine_graphs SET latest=? WHERE space_id=? AND id=?", v.Version, a.Space, d.ID); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "engine.publish", d.ID+"."+strconv.FormatInt(v.Version, 10))
	})
	return v, err
}
