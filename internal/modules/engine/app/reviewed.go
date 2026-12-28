package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func manualEntry(d api.GraphDraft) bool {
	count := 0
	for _, n := range d.Nodes {
		if n.Type == "engine.start" {
			count++
			if len(n.Environment) != 0 || n.ID != "start" || !slices.Equal(n.Sources, []string{"MANUAL"}) {
				return false
			}
		}
	}
	return count == 1
}

// ReviewedTarget accepts only a single manual entry on the current draft
// and on any active version. A paused entry is never implicitly re-enabled.
func (s *Service) ReviewedTarget(ctx context.Context, tx *sql.Tx, a access.Subject, id string, revision int64) (api.GraphSummary, error) {
	if id == "" || revision < 1 || s.Bus.Require(ctx, tx, "engine") != nil {
		return api.GraphSummary{}, access.ErrDenied
	}
	d, err := s.previewBase(ctx, tx, a, id, revision)
	if err != nil {
		return api.GraphSummary{}, err
	}
	if !manualEntry(d.Draft) {
		return api.GraphSummary{}, access.ErrDenied
	}
	if d.Latest > 0 {
		active, err := s.activePlan(ctx, tx, a.Space, api.GraphRef{ID: id, Version: d.Latest})
		if err != nil || !manualEntry(active.Draft) {
			return api.GraphSummary{}, access.ErrDenied
		}
	}
	return d.GraphSummary, nil
}

// SaveReviewedDraft can only replace the exact existing draft. It cannot
// rename, create, publish, modify a rule or call a running entry.
func (s *Service) SaveReviewedDraft(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SaveGraph, digest, cause string) (api.GraphSummary, error) {
	var out api.GraphSummary
	if cause == "" || digest == "" || !manualEntry(in.Draft) {
		return out, access.ErrInvalid
	}
	current, err := s.ReviewedTarget(ctx, tx, a, in.ID, in.Revision)
	if err != nil {
		return out, err
	}
	if current.Name != in.Name {
		return out, access.ErrConflict
	}
	preview, err := s.PreviewDraft(ctx, tx, a, in)
	if err != nil {
		return out, err
	}
	if preview.Plan == nil || preview.Plan.Digest != digest {
		return out, access.ErrConflict
	}
	err = s.saveGraph(ctx, tx, a, in, cause, &out)
	if err != nil {
		return api.GraphSummary{}, err
	}
	return out, nil
}

// Only the editor detail projection carries a checkpoint. Never include the
// prior canvas in adapter context, read-only responses or the approval queue.
func replacedDraft(ctx context.Context, tx *sql.Tx, space string, g api.GraphSummary) (*api.ReplacedDraft, error) {
	previous := &api.ReplacedDraft{Revision: g.Revision - 1}
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT before_review,review_operation FROM engine_graphs
 WHERE space_id=? AND id=? AND revision=? AND before_review IS NOT NULL AND review_operation<>''`, space, g.ID, g.Revision).Scan(&raw, &previous.OperationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(raw, &previous.Draft); err != nil {
		return nil, err
	}
	return previous, nil
}
