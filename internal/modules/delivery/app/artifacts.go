package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type original struct {
	Meta    api.Artifact
	Content domain.Content
	Ref     []byte
}

func (s *Service) recordCheck(ctx context.Context, tx *sql.Tx, a access.Subject, id, action string, ok bool) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO delivery_checks(space_id,artifact_id,id,at,actor,action,valid) VALUES(?,?,?,?,?,?,?)", a.Space, id, rand.Text(), s.Bus.Now().UnixMilli(), a.Member, action, ok)
	return err
}

func (s *Service) register(ctx context.Context, tx *sql.Tx, a access.Subject, v original) error {
	v.Meta.CreatedAt = s.Bus.Now().UnixMilli()
	raw, err := json.Marshal(v.Meta)
	if err != nil {
		return err
	}
	if _, _, err := blob.Describe(v.Ref); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO delivery_artifacts(space_id,project_id,id,build_id,created_at,digest,metadata,content) VALUES(?,?,?,?,?,?,?,?)", a.Space, v.Meta.ProjectID, v.Meta.ID, v.Meta.BuildID, v.Meta.CreatedAt, v.Meta.Digest, raw, v.Ref)
	if err != nil {
		return err
	}
	return s.recordCheck(ctx, tx, a, v.Meta.ID, "receive", true)
}

func (s *Service) readOriginal(ctx context.Context, tx *sql.Tx, space string, ref api.ArtifactRef) (original, error) {
	var v original
	var raw, data []byte
	var digest, buildID string
	var at int64
	err := tx.QueryRowContext(ctx, "SELECT digest,build_id,created_at,metadata,content FROM delivery_artifacts WHERE space_id=? AND project_id=? AND id=?", space, ref.ProjectID, ref.ID).Scan(&digest, &buildID, &at, &raw, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return v, access.ErrConflict
	}
	if err != nil {
		return v, err
	}
	if json.Unmarshal(raw, &v.Meta) != nil || v.Meta.ID != ref.ID || v.Meta.ProjectID != ref.ProjectID || v.Meta.Digest != digest || v.Meta.BuildID != buildID ||
		v.Meta.CreatedAt != at || v.Meta.Location != "delivery/"+ref.ID || !domain.Products([]api.BuildProduct{v.Meta.Product}) {
		return original{}, access.ErrConflict
	}
	if _, err := domain.WorkspacePaths([]api.BuildProduct{v.Meta.Product}, v.Meta.ExcludePaths); err != nil {
		return original{}, access.ErrConflict
	}
	if blob.Inline(data) {
		if json.Unmarshal(data, &v.Content) != nil || !v.Content.Matches(v.Meta) {
			return original{Meta: v.Meta}, access.ErrConflict
		}
	} else {
		if _, _, err := blob.Describe(data); err != nil || !domain.Platform(v.Meta.Platform) || v.Meta.Bytes < 0 || v.Meta.Entries < 0 ||
			v.Meta.Product.Kind == "file" && v.Meta.Entries != 1 || v.Meta.Product.Kind == "directory" && v.Meta.Executable {
			return original{Meta: v.Meta}, access.ErrConflict
		}
		v.Ref = data
	}
	return v, nil
}

func (s *Service) Artifacts(ctx context.Context, in api.ArtifactQuery) (api.ArtifactPage, error) {
	out := api.ArtifactPage{Items: []api.Artifact{}}
	err := s.LocalRead(ctx, "delivery.artifacts", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Offset < 0 || len(in.ID) > 128 || (in.ID != "" && in.Offset != 0) {
			return access.ErrInvalid
		}
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		out.CanPrune = s.Demand(ctx, tx, "delivery.prune", projects.Scope(in.ProjectID)) == nil
		rows, err := tx.QueryContext(ctx, "SELECT metadata, EXISTS (SELECT 1 FROM delivery_holds h WHERE h.space_id=delivery_artifacts.space_id AND h.artifact_id=delivery_artifacts.id AND h.consumer='manual') FROM delivery_artifacts WHERE space_id=? AND project_id=? AND (?='' OR id=?) ORDER BY created_at DESC,id LIMIT 51 OFFSET ?", a.Space, in.ProjectID, in.ID, in.ID, in.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) == 50 {
				out.More = true
				break
			}
			var raw []byte
			var v api.Artifact
			var manual bool
			if err := rows.Scan(&raw, &manual); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &v); err != nil || v.ProjectID != in.ProjectID || (in.ID != "" && v.ID != in.ID) {
				return access.ErrConflict
			}
			if manual {
				out.Kept = append(out.Kept, v.ID)
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ArtifactPage{}, err
	}
	return out, nil
}

func (s *Service) retentionReference(ctx context.Context, tx *sql.Tx, space string, v api.Artifact) (string, error) {
	now := s.Bus.Now()
	var reason string
	err := tx.QueryRowContext(ctx, `SELECT CASE
 WHEN EXISTS(SELECT 1 FROM delivery_holds WHERE space_id=?1 AND artifact_id=?2 AND consumer='manual') THEN 'manual'
 WHEN EXISTS(SELECT 1 FROM delivery_holds WHERE space_id=?1 AND artifact_id=?2) THEN 'held'
 WHEN EXISTS(SELECT 1 FROM delivery_plans WHERE space_id=? AND artifact_id=? AND expires_at>?) THEN 'plan'
 ELSE '' END`, space, v.ID, space, v.ID, now.UnixMilli()).Scan(&reason)
	if err != nil || reason != "" {
		return reason, err
	}
	if s.Graph == nil {
		return "", access.ErrDenied
	}
	linked, err := s.Graph.ArtifactReferenced(ctx, tx, space, v.ID, v.RunID)
	if linked {
		return "graph", err
	}
	return "", err
}

func (s *Service) Verify(ctx context.Context, in api.ArtifactRef) (api.ArtifactEntry, error) {
	var out api.ArtifactEntry
	var first original
	var actor access.Subject
	var usable bool
	read := func(ctx context.Context, tx *sql.Tx, a access.Subject) (original, bool, error) {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return original{}, false, err
		}
		v, err := s.readOriginal(ctx, tx, a.Space, in)
		if err != nil && (v.Meta.ID == "" || !errors.Is(err, access.ErrConflict)) {
			return original{}, false, err
		}
		return v, err == nil, nil
	}
	err := s.Run(ctx, "delivery.verify", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		actor = a
		first, usable, err = read(ctx, tx, a)
		return err
	})
	if err != nil {
		return api.ArtifactEntry{}, err
	}
	valid := false
	if usable {
		err := first.check(ctx, s, actor.Space, nil)
		valid = err == nil
		if errors.Is(err, domain.ErrWorkspaceExcluded) {
			out.InvalidReason = "workspace_excluded"
		}
	}
	if err := ctx.Err(); err != nil {
		return api.ArtifactEntry{}, err
	}
	err = s.Run(ctx, "delivery.verify", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, ok, err := read(ctx, tx, a)
		if err != nil {
			return err
		}
		if a != actor || ok != usable || !reflect.DeepEqual(first.Meta, v.Meta) || !bytes.Equal(first.Ref, v.Ref) {
			return access.ErrConflict
		}
		out.Valid = valid
		out.Artifact = v.Meta
		if err := s.recordCheck(ctx, tx, a, v.Meta.ID, "verify", out.Valid); err != nil {
			return err
		}
		out.Retention, err = s.retention(ctx, tx, a.Space, v.Meta)
		out.Retained = out.Retention != ""
		if err != nil {
			return err
		}
		out.Checks, err = artifactChecks(ctx, tx, a.Space, v.Meta.ID)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.verify", in.ID)
	})
	if err != nil {
		return api.ArtifactEntry{}, err
	}
	return out, nil
}

func (s *Service) inspectPrune(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef) (api.Artifact, error) {
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.prune"); err != nil {
		return api.Artifact{}, err
	}
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
		return api.Artifact{}, err
	}
	v, err := s.readOriginal(ctx, tx, a.Space, ref)
	if err != nil {
		return api.Artifact{}, err
	}
	protected, err := s.retention(ctx, tx, a.Space, v.Meta)
	if err != nil {
		return api.Artifact{}, err
	}
	if protected != "" {
		return api.Artifact{}, access.ErrConflict
	}
	return v.Meta, nil
}
func (s *Service) ReviewPrune(ctx context.Context, in api.ArtifactReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.prune", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspectPrune(ctx, tx, a, in.Ref)
	})
}
func (s *Service) Prune(ctx context.Context, in api.ArtifactApply) error {
	var key blob.Key
	err := s.Run(ctx, "delivery.prune", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, err := s.inspectPrune(ctx, tx, a, in.Ref)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.prune", v); err != nil {
			return err
		}
		key, err = s.removeOriginal(ctx, tx, a, v)
		return err
	})
	if err == nil {
		// The owner is gone. A locked file is collected on the next startup.
		_ = key.Remove(s.Bus.DB)
	}
	return err
}

func artifactChecks(ctx context.Context, tx *sql.Tx, space, id string) ([]api.ArtifactCheck, error) {
	items := []api.ArtifactCheck{}
	rows, err := tx.QueryContext(ctx, "SELECT id,at,actor,action,valid FROM delivery_checks WHERE space_id=? AND artifact_id=? ORDER BY at DESC,rowid DESC LIMIT 20", space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item api.ArtifactCheck
		if err := rows.Scan(&item.ID, &item.At, &item.Actor, &item.Action, &item.Valid); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}
