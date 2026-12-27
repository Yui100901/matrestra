package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) RelatedDevices(ctx context.Context, tx *sql.Tx, a access.Subject, r api.Resource) ([]api.CatalogRelation, error) {
	if r.Owner != "nodes" {
		return nil, nil
	}
	if err := s.Demand(ctx, tx, "identity.read", r.Scope); err != nil {
		return nil, err
	}
	var id, typ string
	err := tx.QueryRowContext(ctx, "SELECT id,type_id FROM device_identities WHERE space_id=? AND node_id=?", a.Space, r.ID).Scan(&id, &typ)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	current, err := s.Resolve(ctx, tx, a.Space, r.ID)
	if err != nil || current.TypeID != typ || current.Retired {
		return nil, err
	}
	return []api.CatalogRelation{{Kind: "device", ID: id, Name: r.Name}}, nil
}
