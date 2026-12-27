package app

import (
	"context"
	"database/sql"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindClients(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	if err := s.Check(ctx, tx, "clients.read"); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,name,kind,enabled FROM client_apps WHERE space_id=?", a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, kind string
		var enabled bool
		if err := rows.Scan(&id, &name, &kind, &enabled); err != nil {
			return err
		}
		status := "disabled"
		if enabled {
			status = "enabled"
		}
		into.Add(api.ResourceHit{ID: id, Name: name, Kind: "client", Status: status}, "控制端应用", kind)
	}
	return rows.Err()
}
