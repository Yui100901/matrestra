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
func (s *Service) Tasks(ctx context.Context, q api.TaskQuery) (api.TaskPage, error) {
	var out api.TaskPage
	err := s.Run(ctx, "engine.tasks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "engine.read")
		if err != nil {
			return err
		}
		if err := tasklist.Validate(q); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT r.id,r.graph_id,g.name,r.version,r.member,r.status,r.updated_at
 FROM engine_runs r JOIN engine_versions g ON g.space_id=r.space_id AND g.graph_id=r.graph_id AND g.version=r.version
 WHERE r.space_id=?1 AND (?2=0 OR (r.updated_at,r.id)<(?2,?3)) ORDER BY r.updated_at DESC,r.id DESC`, a.Space, q.Before, q.ID)
		if err != nil {
			return err
		}
		out, err = tasklist.Read(q, rows, func(rows *sql.Rows) (api.TaskSummary, error) {
			var v api.TaskSummary
			var version int64
			if err := rows.Scan(&v.ID, &v.Object, &v.Name, &version, &v.Actor, &v.Status, &v.UpdatedAt); err != nil {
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
