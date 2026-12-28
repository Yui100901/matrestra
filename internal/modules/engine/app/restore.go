package app

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Compilation orders nodes by id but preserves the observable order of
// outgoing edges. A different editor insertion order alone is not a change.
func samePublishedDraft(current, published api.GraphDraft) bool {
	current.Nodes = slices.Clone(current.Nodes)
	slices.SortFunc(current.Nodes, func(a, b api.GraphNode) int { return cmp.Compare(a.ID, b.ID) })
	return reflect.DeepEqual(current, published)
}

// Restore creates one draft revision from a stored plan. The latest published
// version, its rules and active runs remain untouched. Like reviewed saves,
// keep the replaced draft as the editor's one-step recovery point.
func (s *Service) Restore(ctx context.Context, in api.RestoreGraph) (api.GraphSummary, error) {
	var out api.GraphSummary
	err := s.Run(ctx, "engine.restore", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if !runKey.MatchString(in.ID) || in.Version < 1 || in.Revision < 1 || in.Latest < in.Version || len(in.Digest) != 64 {
			return access.ErrInvalid
		}
		if err := s.Demand(ctx, tx, "engine.edit", contract.Scope(in.ID)); err != nil {
			return err
		}
		current, err := s.previewBase(ctx, tx, a, in.ID, in.Revision)
		if err != nil {
			return err
		}
		var project string
		if err = tx.QueryRowContext(ctx, "SELECT project_id FROM engine_graphs WHERE space_id=? AND id=?", a.Space, in.ID).Scan(&project); err != nil {
			return checked(err)
		}
		if project != in.ProjectID || project != "" && s.CheckProject == nil {
			return access.ErrDenied
		}
		if project != "" {
			if err = s.CheckProject(ctx, tx, a, project, false); err != nil {
				return err
			}
		}
		// Publishing can advance latest without changing the draft revision.
		if current.Latest != in.Latest {
			return access.ErrConflict
		}
		published, err := s.version(ctx, tx, a.Space, in.GraphRef)
		if err != nil {
			return err
		}
		if !published.Available || published.Release.Digest != in.Digest || samePublishedDraft(current.Draft, published.Plan.Draft) {
			return access.ErrConflict
		}
		save := api.SaveGraph{ID: current.ID, Name: current.Name, Revision: current.Revision, Draft: published.Plan.Draft}
		preview, err := s.PreviewDraft(ctx, tx, a, save)
		if err != nil {
			return err
		}
		if preview.Plan == nil || preview.Plan.Digest != in.Digest {
			return access.ErrConflict
		}
		cause := fmt.Sprintf("restore.%s.v%d.r%d", current.ID, in.Version, current.Revision+1)
		if err = s.saveGraph(ctx, tx, a, save, cause, &out); err != nil {
			return err
		}
		if out.Latest != in.Latest {
			return access.ErrConflict
		}
		out.ProjectID = project
		return s.Audit(ctx, tx, a, "engine.restore", cause)
	})
	if err != nil {
		return api.GraphSummary{}, err
	}
	return out, nil
}
