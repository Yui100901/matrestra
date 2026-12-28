package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Rank each declared output independently. A build can publish several
// products; publishing a new client should never age out a server binary.
// Only committed, successful build outputs enter delivery_artifacts.
const rankedArtifacts = `SELECT id, CASE WHEN ?3 THEN metadata END, DENSE_RANK() OVER (
        PARTITION BY json_extract(CAST(metadata AS TEXT),'$.product.name'),
        json_extract(CAST(metadata AS TEXT),'$.product.kind'),
        json_extract(CAST(metadata AS TEXT),'$.platform'),
        COALESCE(json_extract(CAST(metadata AS TEXT),'$.environment'),'')
        ORDER BY created_at DESC,build_id DESC) AS build_rank
    FROM delivery_artifacts WHERE space_id=?1 AND project_id=?2
    ORDER BY created_at,id LIMIT ?4 OFFSET ?5`

func (s *Service) retention(ctx context.Context, tx *sql.Tx, space string, v api.Artifact) (string, error) {
	rules, err := loadRetention(ctx, tx, space, v.ProjectID)
	if err != nil {
		return "", err
	}
	ranks := map[string]int64{v.ID: 0}
	if err = selectedRanks(ctx, tx, space, v.ProjectID, ranks); err != nil {
		return "", err
	}
	if rules.exceeded(v, ranks[v.ID], s.Bus.Now().UnixMilli()) == "" {
		return "age", nil
	}
	return s.retentionReference(ctx, tx, space, v)
}

func (s *Service) cleanupAccess(ctx context.Context, tx *sql.Tx, a access.Subject, project string) error {
	for _, p := range []string{"delivery.artifacts", "delivery.prune"} {
		if _, err := s.authorize(ctx, tx, a, project, p); err != nil {
			return err
		}
	}
	return nil
}

// A manual hold is deliberately separate from deployment and migration
// references. Clearing it never removes another consumer's protection.
func (s *Service) KeepArtifact(ctx context.Context, in api.ArtifactKeep) error {
	return s.Run(ctx, "delivery.keep", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.cleanupAccess(ctx, tx, a, in.ProjectID); err != nil {
			return err
		}
		if _, err := s.readOriginal(ctx, tx, a.Space, in.ArtifactRef); err != nil {
			return err
		}
		action := "delivery.keep"
		var result sql.Result
		var err error
		if in.Keep {
			result, err = tx.ExecContext(ctx, "INSERT INTO delivery_holds(space_id,artifact_id,consumer) VALUES(?,?,'manual') ON CONFLICT DO NOTHING", a.Space, in.ID)
		} else {
			action = "delivery.unkeep"
			result, err = tx.ExecContext(ctx, "DELETE FROM delivery_holds WHERE space_id=? AND artifact_id=? AND consumer='manual'", a.Space, in.ID)
		}
		if err != nil {
			return err
		}
		if count, err := result.RowsAffected(); err != nil || count == 0 {
			return err
		}
		return s.Audit(ctx, tx, a, action, in.ID)
	})
}

const cleanupPageSize = 50

func (s *Service) CleanupPage(ctx context.Context, in api.ArtifactQuery) (api.ArtifactCleanupPage, error) {
	out := api.ArtifactCleanupPage{Items: []api.ArtifactCandidate{}}
	err := s.LocalRead(ctx, "delivery.cleanup_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.ID != "" || in.Offset < 0 || in.Filter != nil {
			return access.ErrInvalid
		}
		if err := s.cleanupAccess(ctx, tx, a, in.ProjectID); err != nil {
			return err
		}
		rules, err := loadRetention(ctx, tx, a.Space, in.ProjectID)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, rankedArtifacts, a.Space, in.ProjectID, true, cleanupPageSize+1, in.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		now := s.Bus.Now().UnixMilli()
		out.Next = in.Offset
		for rows.Next() {
			if out.Next-in.Offset == cleanupPageSize {
				out.More = true
				break
			}
			out.Next++
			var raw []byte
			var id string
			var v api.Artifact
			var rank int64
			if err = rows.Scan(&id, &raw, &rank); err != nil {
				return err
			}
			if json.Unmarshal(raw, &v) != nil || v.ID != id || v.ProjectID != in.ProjectID {
				return access.ErrConflict
			}
			reason := rules.exceeded(v, rank, now)
			if reason == "" {
				out.Protected++
				continue
			}
			protected, err := s.retentionReference(ctx, tx, a.Space, v)
			if err != nil {
				return err
			}
			if protected != "" {
				out.Protected++
				continue
			}
			// Inconsistent originals are never offered for removal.
			if _, err = s.readOriginal(ctx, tx, a.Space, api.ArtifactRef{ProjectID: in.ProjectID, ID: id}); err != nil {
				if errors.Is(err, access.ErrConflict) {
					out.Protected++
					continue
				}
				return err
			}
			out.Items = append(out.Items, api.ArtifactCandidate{ID: id, Product: v.Product.Name, Digest: v.Digest, Bytes: v.Bytes, CreatedAt: v.CreatedAt, BuildID: v.BuildID, Rank: rank, Reason: reason})
		}
		return rows.Err()
	})
	if err != nil {
		return api.ArtifactCleanupPage{}, err
	}
	return out, nil
}

// One static query serves a whole selection. Only IDs and ranks cross
// the SQL boundary here, and every selected original is checked separately.
func selectedRanks(ctx context.Context, tx *sql.Tx, space, project string, ranks map[string]int64) error {
	rows, err := tx.QueryContext(ctx, rankedArtifacts, space, project, false, -1, 0)
	if err != nil {
		return err
	}
	defer rows.Close()
	remaining := len(ranks)
	for rows.Next() {
		var id string
		var rank int64
		var blank []byte
		if err = rows.Scan(&id, &blank, &rank); err != nil {
			return err
		}
		if _, ok := ranks[id]; ok {
			ranks[id] = rank
			remaining--
			if remaining == 0 {
				return nil
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return access.ErrConflict
}

func (s *Service) inspectCleanup(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ArtifactSelection) ([]api.Artifact, error) {
	if len(in.Items) == 0 || len(in.Items) > cleanupPageSize {
		return nil, access.ErrInvalid
	}
	if err := s.cleanupAccess(ctx, tx, a, in.ProjectID); err != nil {
		return nil, err
	}
	rules, err := loadRetention(ctx, tx, a.Space, in.ProjectID)
	if err != nil {
		return nil, err
	}
	ranks := make(map[string]int64, len(in.Items))
	for _, v := range in.Items {
		if v.ID == "" || v.Digest == "" {
			return nil, access.ErrInvalid
		}
		if _, exists := ranks[v.ID]; exists {
			return nil, access.ErrInvalid
		}
		ranks[v.ID] = 0
	}
	if err = selectedRanks(ctx, tx, a.Space, in.ProjectID, ranks); err != nil {
		return nil, err
	}
	out := make([]api.Artifact, 0, len(in.Items))
	now := s.Bus.Now().UnixMilli()
	for _, item := range in.Items {
		v, err := s.readOriginal(ctx, tx, a.Space, api.ArtifactRef{ProjectID: in.ProjectID, ID: item.ID})
		if err != nil {
			return nil, err
		}
		if v.Meta.Digest != item.Digest || rules.exceeded(v.Meta, ranks[item.ID], now) == "" {
			return nil, access.ErrConflict
		}
		reason, err := s.retentionReference(ctx, tx, a.Space, v.Meta)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			return nil, access.ErrConflict
		}
		out = append(out, v.Meta)
	}
	return out, nil
}

func (s *Service) ReviewCleanup(ctx context.Context, in api.ArtifactSelection) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.cleanup", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectCleanup(ctx, tx, a, in)
	})
}

// Commit the checked selection as one unit. Files may be unlinked only
// after commit, exactly like single-original cleanup.
func (s *Service) Cleanup(ctx context.Context, in api.ArtifactCleanupApply) error {
	var keys []blob.Key
	err := s.Run(ctx, "delivery.cleanup", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		items, err := s.inspectCleanup(ctx, tx, a, in.Selection)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.cleanup", items); err != nil {
			return err
		}
		for _, item := range items {
			key, err := s.removeOriginal(ctx, tx, a, item)
			if err != nil {
				return err
			}
			keys = append(keys, key)
		}
		return nil
	})
	if err == nil {
		for _, key := range keys {
			_ = key.Remove(s.Bus.DB)
		}
	}
	return err
}

func (s *Service) removeOriginal(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Artifact) (blob.Key, error) {
	result, err := tx.ExecContext(ctx, "DELETE FROM delivery_artifacts WHERE space_id=? AND project_id=? AND id=? AND digest=?", a.Space, v.ProjectID, v.ID, v.Digest)
	if err != nil {
		return blob.Key{}, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return blob.Key{}, access.ErrConflict
	}
	return blob.Key{Space: a.Space, ID: v.ID, Artifact: true}, s.Audit(ctx, tx, a, "delivery.prune", v.ID)
}
