package tasklist

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Reviews takes ownership of a pending candidate stream ordered by time and
// ID descending. A stale or inaccessible record contributes neither to Total
// nor to pagination. Unexpected source failures must not look like zero work.
// The first columns are ID and object. Optional additional scan destinations
// let the resolver use a snapshot from this row instead of loading it again.
func Reviews(q api.ReviewQuery, rows *sql.Rows, resolve func(id, object string) (api.ReviewTask, error), fields ...any) (api.ReviewPage, error) {
	defer rows.Close()
	var empty api.ReviewPage
	if err := Validate(api.TaskQuery{Before: q.Before, ID: q.ID}); err != nil {
		return empty, err
	}
	out := api.ReviewPage{Items: []api.ReviewTask{}}
	var id, object string
	dest := append([]any{&id, &object}, fields...)
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return empty, err
		}
		task, err := resolve(id, object)
		if errors.Is(err, access.ErrDenied) || errors.Is(err, access.ErrConflict) {
			continue
		}
		if err != nil {
			return empty, err
		}
		if !task.CanApprove && !task.CanReject {
			continue
		}
		if task.ID != id || task.Object != object || task.CreatedAt <= 0 {
			return empty, access.ErrConflict
		}
		out.Total++
		if q.SummaryOnly || q.Before > 0 && (task.CreatedAt > q.Before || task.CreatedAt == q.Before && id >= q.ID) {
			continue
		}
		if len(out.Items) < Size {
			out.Items = append(out.Items, task)
		} else {
			out.More = true
		}
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	return out, nil
}

// ReviewScope prefilters candidates by the intersection of current ordinary
// grants. The module must still resolve the live target and allowed actions.
func ReviewScope(ctx context.Context, tx *sql.Tx, authority access.Authority, points ...string) (access.Filter, error) {
	filters := make([]access.Filter, 0, len(points))
	for _, point := range points {
		allow, err := authority.ScopeFilter(ctx, tx, point)
		if err != nil {
			return nil, err
		}
		filters = append(filters, allow)
	}
	return func(scope api.Scope) bool {
		for _, allow := range filters {
			if !allow(scope) {
				return false
			}
		}
		return len(filters) > 0
	}, nil
}
