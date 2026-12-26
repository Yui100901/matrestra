package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindServices(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "services.read")
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,name,COALESCE(json_extract(CAST(policy AS TEXT),'$.enabled'),0)
 FROM service_records WHERE space_id=?`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		var enabled bool
		if err := rows.Scan(&id, &name, &enabled); err != nil {
			return err
		}
		if allow(contract.Scope(id)) {
			status := "disabled"
			if enabled {
				status = "enabled"
			}
			into.Add(api.ResourceHit{ID: id, Name: name, Kind: "service", Status: status}, "服务")
		}
	}
	return rows.Err()
}
