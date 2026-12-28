package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// CheckGraphArtifact only resolves metadata inside the graph transaction.
// The target's normal preflight still verifies bytes before any transfer.
func (s *Service) CheckGraphArtifact(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef, parent string, expected *api.BuildProduct) error {
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
		return err
	}
	v, err := s.readOriginal(ctx, tx, a.Space, ref)
	if err != nil {
		return err
	}
	if parent != "" && v.Meta.RunID != parent || expected != nil && *expected != v.Meta.Product {
		return access.ErrInvalid
	}
	var valid bool
	err = tx.QueryRowContext(ctx, `SELECT valid FROM delivery_checks WHERE space_id=? AND artifact_id=? ORDER BY at DESC,rowid DESC LIMIT 1`, a.Space, ref.ID).Scan(&valid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !valid {
		return access.ErrConflict
	}
	return nil
}

// A project may use the same product name with different paths across
// versions. Only group a run after matching the whole frozen definition.
func (s *Service) ArtifactBuilds(ctx context.Context, q api.ArtifactBuildQuery) (api.ArtifactBuildPage, error) {
	out := api.ArtifactBuildPage{Items: []api.ArtifactBuild{}}
	err := s.LocalRead(ctx, "delivery.artifacts", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, q.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		if s.Graph == nil {
			return access.ErrDenied
		}
		if len(q.Products) == 0 || len(q.Products) > 32 || utf8.RuneCountInString(q.Search) > 200 || len(q.RunID) > 128 || len(q.Before) > 128 ||
			q.RunID != "" && (q.Search != "" || q.Before != "") {
			return access.ErrInvalid
		}
		wanted := map[api.BuildProduct]bool{}
		for _, item := range q.Products {
			if !domain.Products([]api.BuildProduct{item}) {
				return access.ErrInvalid
			}
			wanted[item] = true
		}
		if q.RunID != "" {
			run, err := s.Graph.ArtifactBuild(ctx, tx, a, q.ProjectID, q.RunID)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, run)
		}
		rows, err := tx.QueryContext(ctx, `SELECT metadata,id,build_id,digest FROM delivery_artifacts
			WHERE space_id=? AND project_id=? AND (?='' OR json_extract(CAST(metadata AS TEXT),'$.runId')=?)
			ORDER BY created_at DESC,id DESC`, a.Space, q.ProjectID, q.RunID, q.RunID)
		if err != nil {
			return err
		}
		defer rows.Close()
		term := strings.ToLower(strings.TrimSpace(q.Search))
		before := q.Before
		seen := map[string]bool{}
		for rows.Next() {
			var raw []byte
			var id, build, digest string
			var item api.Artifact
			if err := rows.Scan(&raw, &id, &build, &digest); err != nil {
				return err
			}
			if json.Unmarshal(raw, &item) != nil || item.ProjectID != q.ProjectID || item.ID != id || item.BuildID != build || item.Digest != digest {
				return access.ErrConflict
			}
			if !wanted[item.Product] || item.RunID == "" {
				continue
			}
			if q.RunID != "" {
				if item.Version != out.Items[0].Version || item.RunID != q.RunID {
					return access.ErrConflict
				}
				err = s.CheckGraphArtifact(ctx, tx, a, api.ArtifactRef{ProjectID: q.ProjectID, ID: id}, q.RunID, &item.Product)
				if errors.Is(err, access.ErrConflict) {
					continue
				}
				if err != nil {
					return err
				}
				out.Artifacts = append(out.Artifacts, item)
				continue
			}
			if seen[item.RunID] {
				continue
			}
			seen[item.RunID] = true
			if before != "" && before != item.RunID {
				continue
			}
			run, err := s.Graph.ArtifactBuild(ctx, tx, a, q.ProjectID, item.RunID)
			if errors.Is(err, access.ErrDenied) {
				continue
			}
			if err != nil {
				return err
			}
			if !strings.Contains(strings.ToLower(run.Name), term) && !strings.Contains(strings.ToLower(run.RunID), term) {
				continue
			}
			if before != "" {
				before = ""
				continue
			}
			if len(out.Items) == 30 {
				out.More = true
				break
			}
			out.Items = append(out.Items, run)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if before != "" {
			return access.ErrInvalid
		}
		return nil
	})
	if err != nil {
		return api.ArtifactBuildPage{}, err
	}
	return out, nil
}
