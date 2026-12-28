package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

// Tasks lists manual reconciliation cases only. The parent owns its own
// progress for group or graph dispatches. Never expire or send while listing.
func (s *Service) Tasks(ctx context.Context, q api.TaskQuery) (api.ActionTaskPage, error) {
	out := api.ActionTaskPage{Items: []api.TaskSummary{}}
	err := s.LocalRead(ctx, "actions.tasks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := tasklist.Validate(q); err != nil {
			return err
		}
		allowed, err := s.ScopeFilter(ctx, tx, "actions.read")
		if err != nil {
			return err
		}
		list, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		names := make(map[string]string)
		for _, n := range list {
			if !n.Retired && allowed(nodes.Scope(n)) {
				names[n.ID] = n.Name
			}
		}
		if len(names) == 0 || q.State == "running" || q.State == "failed" {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT a.id,t.node_id,a.member_id,t.finding,
 max(a.accepted_at,t.sent_at,t.finished_at,t.late_at,t.checked_at) AS updated
 FROM action_operations a JOIN action_targets t ON t.operation_id=a.id AND t.space_id=a.space_id
 WHERE a.space_id=? AND a.source='manual' AND t.state='unknown'
 AND (?='' OR CASE WHEN t.finding='' THEN 'pending' ELSE 'finished' END=?)
 ORDER BY updated DESC,a.id DESC`, a.Space, q.State, q.State)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.TaskSummary
			if err := rows.Scan(&v.ID, &v.Object, &v.Actor, &v.Status, &v.UpdatedAt); err != nil {
				return err
			}
			name, ok := names[v.Object]
			if !ok {
				continue
			}
			out.Total++
			if q.Before > 0 && (v.UpdatedAt > q.Before || v.UpdatedAt == q.Before && v.ID >= q.ID) {
				continue
			}
			if len(out.Items) == tasklist.Size {
				out.More = true
				continue
			}
			v.Name, v.State = name, "finished"
			if v.Status == "" {
				v.State, v.Status = "pending", "unknown"
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ActionTaskPage{}, err
	}
	return out, nil
}
