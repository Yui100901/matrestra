// Package tasklist pages small read-only summaries. Queries, state mapping
// and permissions stay in each source module.
package tasklist

import (
	"database/sql"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const Size = 30

func Validate(q api.TaskQuery) error {
	if !slices.Contains([]string{"", "running", "pending", "failed", "finished"}, q.State) || q.Before < 0 || (q.Before == 0) != (q.ID == "") || len(q.ID) > 128 {
		return access.ErrInvalid
	}
	return nil
}

// Read takes ownership of rows ordered by updated_at and id descending.
// A zero summary stays hidden. Only visible rows count towards More.
func Read(q api.TaskQuery, rows *sql.Rows, decode func(*sql.Rows) (api.TaskSummary, error)) (api.TaskPage, error) {
	var empty api.TaskPage
	defer rows.Close()
	out := api.TaskPage{Items: []api.TaskSummary{}}
	for rows.Next() {
		v, err := decode(rows)
		if err != nil {
			return empty, err
		}
		if v.ID == "" || q.State != "" && q.State != v.State {
			continue
		}
		if len(out.Items) == Size {
			out.More = true
			break
		}
		out.Items = append(out.Items, v)
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	return out, nil
}
