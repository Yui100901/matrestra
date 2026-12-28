package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ContainerSelectors is an in-process safety check, not a list operation.
// A disabled source may still be attached to a service and is reserved as
// well. Never return source names, owners, credentials or captured content.
func (s *Service) ContainerSelectors(ctx context.Context, tx *sql.Tx, space string, retain func(string) bool) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT target,selector,source FROM log_sources WHERE space_id=? AND kind='container'", space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var selectors []string
	for rows.Next() {
		var target, selector string
		var raw []byte
		if err := rows.Scan(&target, &selector, &raw); err != nil {
			return nil, err
		}
		var source api.LogSource
		if json.Unmarshal(raw, &source) != nil || source.Kind != "container" || source.Target != target || source.Selector != selector {
			return nil, access.ErrConflict
		}
		if retain(target) {
			selectors = append(selectors, selector)
		}
	}
	return selectors, rows.Err()
}
