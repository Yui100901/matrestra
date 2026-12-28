package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) canRead(ctx context.Context, tx *sql.Tx, v api.SceneInstance) error {
	if err := s.Demand(ctx, tx, "projects.read", projects.Scope(v.ProjectID)); err != nil {
		return err
	}
	return s.Demand(ctx, tx, "scenes.read", contract.Scope(v))
}

// Redact inaccessible subtrees, including descendants of a hidden caller.
// Reading history never advances a waiting graph or releases a device.
func (s *Service) visible(ctx context.Context, tx *sql.Tx, r *invocation) (api.SceneInvocation, error) {
	v := r.View
	v.Calls = []api.SceneCall{}
	shown := map[string]bool{"": true}
	for i, c := range r.View.Calls {
		if !shown[c.Parent] {
			continue
		}
		instance := api.SceneInstance{ID: c.Operation.InstanceID, ProjectID: c.ProjectID, Environment: c.Environment}
		if err := s.canRead(ctx, tx, instance); err != nil {
			if i != 0 && errors.Is(err, access.ErrDenied) {
				continue
			}
			return api.SceneInvocation{}, err
		}
		shown[c.ID] = true
		visible := []api.SceneTarget{}
		for _, t := range c.Targets {
			sc := nodes.Scope(api.Node{ID: t.NodeID, Kind: "device"})
			if err := s.Demand(ctx, tx, "actions.read", sc); err != nil {
				if errors.Is(err, access.ErrDenied) || errors.Is(err, work.ErrUnavailable) {
					continue
				}
				return api.SceneInvocation{}, err
			}
			visible = append(visible, t)
		}
		c.Targets = visible
		v.Calls = append(v.Calls, c)
	}
	return v, nil
}

func (s *Service) Get(ctx context.Context, in api.RunRef) (api.SceneInvocation, error) {
	var out api.SceneInvocation
	// Refresh can settle an existing receipt without advancing the graph.
	err := s.Run(ctx, "scenes.get", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		r, err := loadRun(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		root := r.View.Calls[0]
		if err := s.canRead(ctx, tx, api.SceneInstance{ID: root.Operation.InstanceID, ProjectID: root.ProjectID, Environment: root.Environment}); err != nil {
			return err
		}
		if err = s.refresh(ctx, tx, &r); err != nil {
			return err
		}
		out, err = s.visible(ctx, tx, &r)
		return err
	})
	if err != nil {
		return api.SceneInvocation{}, err
	}
	return out, nil
}

func (s *Service) refresh(ctx context.Context, tx *sql.Tx, r *invocation) error {
	if err := s.receipts(ctx, tx, r, false); err != nil {
		return err
	}
	if r.View.State == "running" && r.View.Calls[0].State == "running" {
		r.summarize()
		if r.View.Calls[0].State != "running" {
			return s.finish(ctx, tx, r)
		}
	}
	return nil
}

func (s *Service) History(ctx context.Context, q api.SceneHistory) (api.ScenePage, error) {
	out := api.ScenePage{Items: []api.SceneInvocation{}}
	err := s.LocalRead(ctx, "scenes.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		inst, err := loadInstance(ctx, tx, a.Space, q.InstanceID)
		if err != nil {
			return err
		}
		if err = s.canRead(ctx, tx, inst.View); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT seq,id FROM scene_invocations WHERE space_id=? AND instance_id=? AND (?=0 OR seq<?) ORDER BY seq DESC LIMIT 21`, a.Space, q.InstanceID, q.Before, q.Before)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var seq int64
			var id string
			if err = rows.Scan(&seq, &id); err != nil {
				rows.Close()
				return err
			}
			if len(ids) == 19 {
				out.Next = seq
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(ids) <= 20 {
			out.Next = 0
		} else {
			ids = ids[:20]
		}
		for _, id := range ids {
			r, err := loadRun(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			v, err := s.visible(ctx, tx, &r)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	if err != nil {
		return api.ScenePage{}, err
	}
	return out, nil
}
