package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type historyReader interface {
	ImageHistory(context.Context, string) ([]engine.ImageLayer, error)
}

func (s *Service) ImageHistory(ctx context.Context, in api.ImageHistoryQuery) (api.ImageHistory, error) {
	if in.Offset < 0 || !domain.Digest(in.Image) {
		return api.ImageHistory{}, access.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out := api.ImageHistory{Layers: []api.ImageLayerHistory{}}
	err := s.observe(ctx, in.Target, "containers.read", false, func(b binding, p Policy, guard Guard) error {
		return s.Connect(ctx, b.Actor, b.Machine, p, guard, func(c Engine) error {
			reader, ok := c.(historyReader)
			if !ok {
				return access.ErrDenied
			}
			layers, err := reader.ImageHistory(ctx, in.Image)
			if err != nil {
				return err
			}
			for i, v := range layers {
				if i < in.Offset {
					continue
				}
				if len(out.Layers) == 50 {
					out.More = true
					break
				}
				if !domain.Digest(v.ID) {
					v.ID = ""
				}
				out.Layers = append(out.Layers, api.ImageLayerHistory{ID: v.ID, Bytes: v.Size, CreatedAt: v.Created * 1000})
			}
			return nil
		})
	})
	if err != nil {
		return api.ImageHistory{}, err
	}
	return out, nil
}

// Match successful builds by immutable image ID, never by a reused tag or
// the most recent page of activity. The delivery API owns access to the
// actual artifact and repository pins. Only currently readable source
// engines in this project may contribute a build link.
func (s *Service) ImageBuildOrigins(ctx context.Context, in api.ImageHistoryQuery) (api.ImageBuildOrigins, error) {
	if in.Target.ProjectID == "" || in.Offset < 0 || !domain.Digest(in.Image) {
		return api.ImageBuildOrigins{}, access.ErrInvalid
	}
	out := api.ImageBuildOrigins{Items: []api.ImageBuildOrigin{}}
	err := s.Run(ctx, "containers.image_origins", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, _, err := s.bind(ctx, tx, a, in.Target, "containers.read", api.GraphRef{}, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT snapshot FROM containers_operations
   WHERE space_id=? AND project_id=? AND state='success'
   AND json_extract(CAST(snapshot AS TEXT),'$.kind') IN ('build','dockerfile')
   AND json_extract(CAST(snapshot AS TEXT),'$.image')=?
   ORDER BY created_at DESC,id DESC`, a.Space, in.Target.ProjectID, in.Image)
		if err != nil {
			return err
		}
		defer rows.Close()
		allowed := map[api.ContainerHost]bool{}
		offset := in.Offset
		for rows.Next() {
			var raw []byte
			var o operation
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if json.Unmarshal(raw, &o) != nil || o.Binding.Actor.Space != a.Space || o.ProjectID != in.Target.ProjectID || o.Host.ProjectID != in.Target.ProjectID ||
				o.Host != o.Binding.Host || o.Image != in.Image || o.State != "success" || o.Kind != "build" && o.Kind != "dockerfile" {
				return access.ErrConflict
			}
			if o.Kind == "dockerfile" && (o.Dockerfile == nil || !domain.Digest(o.Dockerfile.ContextDigest) ||
				!domain.Digest(o.Dockerfile.FileDigest) || !s.canReadDockerfile(ctx, tx, a, o)) {
				continue
			}
			// Older records without a verifiable artifact remain available through
			// their original journal, but cannot suggest build parameters.
			if !object.MatchString(o.ArtifactID) || !domain.Digest(o.Digest) || o.RunID == "" || o.Binding.Graph.ID == "" || o.Binding.Graph.Version <= 0 {
				continue
			}
			visible, known := allowed[o.Host]
			if !known {
				live, _, err := s.bind(ctx, tx, a, o.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
				visible = err == nil && live.Host.Engine == o.Host.Engine && live.Host.Fingerprint == o.Host.Fingerprint
				allowed[o.Host] = visible
			}
			if !visible {
				continue
			}
			if offset > 0 {
				offset--
				continue
			}
			if len(out.Items) == 50 {
				out.More = true
				break
			}
			out.Items = append(out.Items, api.ImageBuildOrigin{OperationID: o.ID, ArtifactID: o.ArtifactID, Digest: o.Digest,
				Host: o.Host.Name, Platform: o.Host.Platform, Graph: o.Binding.Graph, RunID: o.RunID, CreatedAt: o.FinishedAt})
		}
		return rows.Err()
	})
	if err != nil {
		return api.ImageBuildOrigins{}, err
	}
	return out, nil
}
