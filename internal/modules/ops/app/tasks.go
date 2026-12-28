package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

func taskState(v api.OpsSummary) (string, string) {
	switch {
	case v.Status == "running":
		return "running", v.Status
	case v.Unconfirmed > 0 || v.Status == "review":
		return "pending", "review"
	case v.Status == "paused":
		return "pending", "paused"
	case v.Stopped > 0 || v.Status == "stopped":
		return "finished", "stopped"
	case v.Status == "success":
		return "finished", "success"
	default:
		return "failed", v.Status
	}
}

// Only return the requesting operator's readable summaries. Never return a
// frozen definition, command output, host selector or an old grant from here.
func (s *Service) Tasks(ctx context.Context, q api.TaskQuery) (api.TaskPage, error) {
	if err := tasklist.Validate(q); err != nil {
		return api.TaskPage{}, err
	}
	var out api.TaskPage
	err := s.LocalRead(ctx, "ops.tasks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := tasklist.ReviewScope(ctx, tx, s.Authority, "ops.read", "nodes.read")
		if err != nil {
			return err
		}
		files, err := s.ScopeFilter(ctx, tx, "ops.file_read")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM ops_runs
 WHERE space_id=?1 AND member=?2
 AND (?3=0 OR (COALESCE(NULLIF(json_extract(CAST(snapshot AS TEXT),'$.Summary.updatedAt'),0),started_at),id)<(?3,?4))
 AND (?5='' OR (?5='running' AND status='running') OR (?5='pending' AND status IN ('paused','review'))
 OR (?5='failed' AND status IN ('failed','blocked')) OR (?5='finished' AND status IN ('success','blocked','stopped')))
 ORDER BY COALESCE(NULLIF(json_extract(CAST(snapshot AS TEXT),'$.Summary.updatedAt'),0),started_at) DESC,id DESC`,
			a.Space, a.Member, q.Before, q.ID, q.State)
		if err != nil {
			return err
		}
		out, err = tasklist.Read(q, rows, func(rows *sql.Rows) (api.TaskSummary, error) {
			var r struct {
				Summary api.OpsSummary
				Frozen  struct {
					Change struct {
						Definition struct {
							Kind  string
							Nodes []string
						}
					}
					Hosts []struct{ Binding struct{ NodeID string } }
				}
			}
			var id string
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				return api.TaskSummary{}, err
			}
			if err := json.Unmarshal(raw, &r); err != nil {
				return api.TaskSummary{}, err
			}
			v, d := r.Summary, r.Frozen.Change.Definition
			if v.ID != id || v.Member != a.Member || len(d.Nodes) == 0 || v.Kind != d.Kind {
				return api.TaskSummary{}, nil
			}
			for _, node := range d.Nodes {
				if !allow(scope(node)) || d.Kind == "read" && (files == nil || !files(scope(node))) {
					return api.TaskSummary{}, nil
				}
			}
			if node := v.HostNode; node != "" {
				if len(d.Nodes) != 1 || d.Nodes[0] != node || len(r.Frozen.Hosts) != 1 || r.Frozen.Hosts[0].Binding.NodeID != node {
					return api.TaskSummary{}, nil
				}
				if err := s.readHost(ctx, tx, a, node); err != nil {
					if errors.Is(err, access.ErrDenied) {
						return api.TaskSummary{}, nil
					}
					return api.TaskSummary{}, err
				}
			}
			if v.UpdatedAt == 0 {
				v.UpdatedAt = v.StartedAt
			}
			state, status := taskState(v)
			return api.TaskSummary{ID: v.ID, Actor: v.Member, Name: v.Name, Status: status, State: state,
				StartedAt: v.StartedAt, UpdatedAt: v.UpdatedAt}, nil
		})
		return err
	})
	if err != nil {
		return api.TaskPage{}, err
	}
	return out, nil
}
