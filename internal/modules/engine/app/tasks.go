package app

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/tasklist"
)

// Tasks uses the immutable version name, not a possibly renamed draft.
func (s *Service) Tasks(ctx context.Context, in api.GraphTaskQuery) (api.TaskPage, error) {
	var out api.TaskPage
	err := s.LocalRead(ctx, "engine.tasks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		q := in.TaskQuery
		if err := tasklist.Validate(q); err != nil {
			return err
		}
		const base = `SELECT r.id,r.graph_id,g.name,r.version,r.member,r.status,r.started_at,r.updated_at
 FROM engine_runs r JOIN engine_versions g ON g.space_id=r.space_id AND g.graph_id=r.graph_id AND g.version=r.version
 WHERE r.space_id=?1`
		var rows *sql.Rows
		if in.RunIDs != nil {
			// Resolve one visible page in a single parameterized query.
			// An empty list must never fall through to the ordinary feed.
			if q != (api.TaskQuery{}) || in.RunID != "" || len(in.RunIDs) == 0 || len(in.RunIDs) > tasklist.Size {
				return access.ErrInvalid
			}
			// Bind one task page and leave unused slots NULL. This keeps the
			// lookup on the indexed table without a JSON virtual table.
			args := make([]any, tasklist.Size+1)
			args[0] = a.Space
			for i, id := range in.RunIDs {
				if id == "" || len(id) > 128 {
					return access.ErrInvalid
				}
				args[i+1] = id
			}
			const batch = base + ` AND r.id IN (
   ?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,
   ?12,?13,?14,?15,?16,?17,?18,?19,?20,?21,
   ?22,?23,?24,?25,?26,?27,?28,?29,?30,?31)
 ORDER BY r.updated_at DESC,r.id DESC`
			rows, err = tx.QueryContext(ctx, batch, args...)
		} else if in.RunID != "" {
			if q != (api.TaskQuery{}) || len(in.RunID) > 128 {
				return access.ErrInvalid
			}
			const byID = base + " AND r.id=?2"
			rows, err = tx.QueryContext(ctx, byID, a.Space, in.RunID)
		} else {
			const feed = base + ` AND (?2=0 OR (r.updated_at,r.id)<(?2,?3)) ORDER BY r.updated_at DESC,r.id DESC`
			rows, err = tx.QueryContext(ctx, feed, a.Space, q.Before, q.ID)
		}
		if err != nil {
			return err
		}
		out, err = tasklist.Read(q, rows, func(rows *sql.Rows) (api.TaskSummary, error) {
			var v api.TaskSummary
			var version int64
			if err := rows.Scan(&v.ID, &v.Object, &v.Name, &version, &v.Actor, &v.Status, &v.StartedAt, &v.UpdatedAt); err != nil {
				return api.TaskSummary{}, err
			}
			if !allow(contract.Scope(v.Object)) {
				return api.TaskSummary{}, nil
			}
			v.Name += " · v" + strconv.FormatInt(version, 10)
			switch v.Status {
			case "running", "waiting":
				v.State = "running"
			case "review":
				v.State = "pending"
			case "success", "cancelled", "skipped":
				v.State = "finished"
			default:
				v.State = "failed"
			}
			return v, nil
		})
		return err
	})
	if err != nil {
		return api.TaskPage{}, err
	}
	return out, nil
}
