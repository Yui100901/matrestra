package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type fanoutPlan struct {
	preview api.FanoutPreview
	digests []string
}

func (s *Service) prepareFanout(ctx context.Context, tx *sql.Tx, a access.Subject, v api.FanoutSpec) (fanoutPlan, error) {
	var empty fanoutPlan
	if s.CheckProject == nil || s.CheckFanout == nil {
		return empty, access.ErrDenied
	}
	if err := s.Check(ctx, tx, "engine.create"); err != nil {
		return empty, err
	}
	if err := s.CheckProject(ctx, tx, a, v.ProjectID, true); err != nil {
		return empty, err
	}
	preview, ok := domain.FanoutDrafts(v)
	if !ok {
		return empty, access.ErrInvalid
	}
	stamp, err := s.CheckFanout(ctx, tx, a, v, api.GraphRef{})
	if err != nil {
		return empty, err
	}
	r, err := s.current(ctx, tx)
	if err != nil {
		return empty, err
	}
	var digests []string
	for _, d := range append([]api.GraphDraft{preview.Build}, preview.Deploy...) {
		if !safeDraft(d) {
			return empty, access.ErrInvalid
		}
		plan, issues := s.compile(ctx, tx, a, r, d)
		if len(issues) > 0 {
			return empty, access.ErrInvalid
		}
		digests = append(digests, plan.Digest)
	}
	raw, err := json.Marshal([]any{a, v, stamp, digests})
	if err != nil {
		return empty, err
	}
	sum := sha256.Sum256(raw)
	preview.Digest = hex.EncodeToString(sum[:])
	return fanoutPlan{preview: preview, digests: digests}, nil
}

func (s *Service) FanoutPreview(ctx context.Context, v api.FanoutSpec) (api.FanoutPreview, error) {
	var out fanoutPlan
	err := s.LocalRead(ctx, "engine.fanout_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.prepareFanout(ctx, tx, a, v)
		return err
	})
	if err != nil {
		return api.FanoutPreview{}, err
	}
	return out.preview, nil
}

// The build uses the ordinary create key. Its unique insertion fences all
// children in the same transaction, including retries after a lost reply.
func (s *Service) FanoutCreate(ctx context.Context, in api.FanoutCreate) (api.FanoutCreated, error) {
	var out api.FanoutCreated
	err := s.Run(ctx, "engine.fanout_create", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.RequestID == "" || len(in.Digest) != 64 {
			return access.ErrInvalid
		}
		v := in.Spec
		plan, err := s.prepareFanout(ctx, tx, a, v)
		if err != nil {
			return err
		}
		if plan.preview.Digest != in.Digest {
			return access.ErrConflict
		}
		var build api.GraphSummary
		if err = s.saveGraph(ctx, tx, a, api.SaveGraph{Name: v.Name, ProjectID: v.ProjectID, Draft: plan.preview.Build, RequestID: in.RequestID}, "", &build); err != nil {
			return err
		}
		out.Build = build.ID
		for i, route := range v.Routes {
			var child api.GraphSummary
			if err = s.saveGraph(ctx, tx, a, api.SaveGraph{Name: route.Name, ProjectID: v.ProjectID, Draft: plan.preview.Deploy[i]}, "", &child); err != nil {
				return err
			}
			raw, err := json.Marshal(route)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO engine_fanout(space_id,project_id,build_id,deploy_id,ordinal,build_digest,deploy_digest,profile,route)
 VALUES(?,?,?,?,?,?,?,?,?)`, a.Space, v.ProjectID, out.Build, child.ID, i, plan.digests[0], plan.digests[i+1], v.Profile, raw); err != nil {
				return err
			}
			out.Deploy = append(out.Deploy, child.ID)
		}
		return s.Audit(ctx, tx, a, "engine.fanout_create", out.Build)
	})
	if err != nil {
		return api.FanoutCreated{}, err
	}
	return out, nil
}
