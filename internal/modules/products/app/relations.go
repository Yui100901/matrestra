package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Product detail hides installation-to-device links without identity.read.
// Enforce the same rule in the reverse direction.
func (s *Service) RelatedProducts(ctx context.Context, tx *sql.Tx, a access.Subject, r api.Resource) ([]api.CatalogRelation, error) {
	if r.Owner != "nodes" {
		return nil, nil
	}
	if err := s.Bus.Require(ctx, tx, "identity"); err != nil {
		return nil, err
	}
	if err := s.Demand(ctx, tx, "identity.read", r.Scope); err != nil {
		return nil, err
	}
	allow, err := s.ScopeFilter(ctx, tx, "products.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT p.id,p.name FROM product_installations i
 JOIN product_registry p ON p.space_id=i.space_id AND p.id=i.product_id
 WHERE i.space_id=? AND i.node_id=? AND i.state='active' ORDER BY p.name,p.id`, a.Space, r.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.CatalogRelation
	for rows.Next() {
		row := api.CatalogRelation{Kind: "product"}
		if err := rows.Scan(&row.ID, &row.Name); err != nil {
			return nil, err
		}
		if allow(contract.Scope(row.ID)) {
			out = append(out, row)
		}
	}
	return out, rows.Err()
}
