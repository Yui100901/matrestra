package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) inputSource(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef) (contract.ArtifactSource, error) {
	if !runKey.MatchString(ref.ID) || !runKey.MatchString(ref.ProjectID) {
		return contract.ArtifactSource{}, access.ErrInvalid
	}
	if s.CheckProject == nil || s.ArtifactSource == nil {
		return contract.ArtifactSource{}, access.ErrDenied
	}
	if err := s.CheckProject(ctx, tx, a, ref.ProjectID, false); err != nil {
		return contract.ArtifactSource{}, err
	}
	src, err := s.ArtifactSource(ctx, tx, a, ref)
	if err != nil {
		return contract.ArtifactSource{}, err
	}
	if src.Item.ProjectID != ref.ProjectID || src.Item.ID != ref.ID {
		return contract.ArtifactSource{}, access.ErrConflict
	}
	return src, nil
}

// ArtifactInputs is a read-only projection. Keep historical provenance separate
// from the list of current, runnable publications. Never send a draft, private
// setting, credential or candidate machine to the caller.
func (s *Service) ArtifactInputs(ctx context.Context, ref api.ArtifactRef) (api.ArtifactInputs, error) {
	out := api.ArtifactInputs{Items: []api.ArtifactInput{}}
	err := s.LocalRead(ctx, "engine.artifact_inputs", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		src, err := s.inputSource(ctx, tx, a, ref)
		if err != nil {
			return err
		}
		out.Artifact = src.Item
		read, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		if v := src.Item; v.RunID != "" && read(contract.Scope(v.GraphID)) {
			var origin string
			err := tx.QueryRowContext(ctx, `SELECT v.name FROM engine_runs r
 JOIN engine_versions v ON v.space_id=r.space_id AND v.graph_id=r.graph_id AND v.version=r.version
 JOIN engine_graphs g ON g.space_id=r.space_id AND g.id=r.graph_id
 WHERE r.space_id=? AND r.id=? AND g.project_id=? AND r.graph_id=? AND r.version=?`, a.Space, v.RunID, ref.ProjectID, v.GraphID, v.Version).Scan(&origin)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			out.Origin = origin
		}
		run, err := s.ScopeFilter(ctx, tx, "engine.run")
		if errors.Is(err, access.ErrDenied) {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id,latest FROM engine_graphs WHERE space_id=? AND project_id=? AND latest>0 ORDER BY name,id", a.Space, ref.ProjectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var graph api.GraphRef
			if err := rows.Scan(&graph.ID, &graph.Version); err != nil {
				return err
			}
			if !read(contract.Scope(graph.ID)) || !run(contract.Scope(graph.ID)) {
				continue
			}
			version, err := s.version(ctx, tx, a.Space, graph)
			if err != nil {
				return err
			}
			if !version.Available {
				continue
			}
			probe := inputProbe{service: s, ctx: ctx, tx: tx, actor: a, source: src, plan: version.Plan, graph: graph}
			for _, entry := range version.Plan.Draft.Nodes {
				if entry.Type != "engine.start" || !slices.Contains(entry.Sources, "MANUAL") {
					continue
				}
				if err := s.checkEnvironment(ctx, tx, a, graph.ID, version.Plan.Draft, entry.ID, "MANUAL"); err != nil {
					continue
				}
				if _, err := s.settings(ctx, tx, a, version.Plan.Draft, entry.ID); err != nil {
					continue
				}
				for _, p := range entry.Parameters {
					uses := probe.match(entry, p, nil)
					if len(uses) == 0 {
						continue
					}
					out.Items = append(out.Items, api.ArtifactInput{GraphRef: graph, Digest: version.Release.Digest, Name: version.Release.Name,
						Entry: entry.ID, EntryLabel: entry.Label, Parameter: p.Name, Label: p.Label, Uses: uses})
				}
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.ArtifactInputs{}, err
	}
	return out, nil
}

// The normal manual admission already resolved overrides and checked the
// active plan version. Recheck the selected release, port, source bytes'
// registered digest and actual consumer permissions in that transaction.
func (s *Service) checkArtifactStart(ctx context.Context, tx *sql.Tx, a access.Subject, plan api.GraphPlan, in api.StartGraph, values []api.GraphValue) error {
	request := in.Artifact
	if err := s.Demand(ctx, tx, "engine.read", contract.Scope(in.ID)); err != nil {
		return err
	}
	if request.Plan != plan.Digest {
		return access.ErrConflict
	}
	expected := api.GraphValue{Name: request.Parameter, Value: request.ID}
	if !slices.Contains(in.Inputs, expected) || !slices.Contains(values, expected) {
		return access.ErrInvalid
	}
	var project string
	if err := tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, in.ID).Scan(&project); err != nil {
		return checked(err)
	}
	if project == "" || project != request.ProjectID {
		return access.ErrDenied
	}
	src, err := s.inputSource(ctx, tx, a, request.ArtifactRef)
	if err != nil {
		return err
	}
	if src.Item.Digest != request.Digest {
		return access.ErrConflict
	}
	probe := inputProbe{service: s, ctx: ctx, tx: tx, actor: a, source: src, plan: plan, graph: in.GraphRef}
	for _, entry := range plan.Draft.Nodes {
		if entry.ID != in.Entry || entry.Type != "engine.start" || !slices.Contains(entry.Sources, "MANUAL") {
			continue
		}
		for _, p := range entry.Parameters {
			if p.Name == request.Parameter && len(probe.match(entry, p, values)) > 0 {
				return nil
			}
		}
	}
	return access.ErrDenied
}
