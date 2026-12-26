package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindPlans(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "ops.read")
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM ops_plans WHERE space_id=? AND member=?", a.Space, a.Member)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var f snapshot
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		d := f.Change.Definition
		if visible(allow, d) {
			into.Add(api.ResourceHit{ID: d.ID, Name: d.Name, Kind: "plan"}, "运维计划")
		}
	}
	return rows.Err()
}
