package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Summaries is an internal one-pass lookup. The caller resolves visibility
// in the same transaction and checks provider availability before use.
func Summaries(ctx context.Context, tx *sql.Tx, space string, ids []string, allow access.Filter) (map[string]api.Resource, error) {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	out := map[string]api.Resource{}
	if len(wanted) == 0 {
		return out, nil
	}
	err := walk(ctx, tx, space, func(r api.Resource) {
		if wanted[r.ID] && !r.Retired && allow(r.Scope) {
			// Directory metadata edits do not change the referenced object or
			// the project impact reviewed by the operator.
			r.UpdatedAt = 0
			out[r.ID] = r
		}
	})
	return out, err
}
