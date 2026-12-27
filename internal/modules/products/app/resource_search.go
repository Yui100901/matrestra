package app

import (
	"context"
	"database/sql"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) ProductNames(ctx context.Context, tx *sql.Tx, a access.Subject) (map[string]string, error) {
	allow, err := s.ScopeFilter(ctx, tx, "products.read")
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,name FROM product_registry WHERE space_id=?", a.Space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		if allow(contract.Scope(id)) {
			names[id] = name
		}
	}
	return names, rows.Err()
}

func (s *Service) FindProducts(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "products.read")
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.name,p.state,coalesce(r.id,''),coalesce(r.label,''),coalesce(r.state,'')
 FROM product_registry p LEFT JOIN product_releases r ON r.space_id=p.space_id AND r.product_id=p.id
 WHERE p.space_id=? ORDER BY p.id`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	var prev string
	for rows.Next() {
		var id, name, state, version, label, status string
		if err := rows.Scan(&id, &name, &state, &version, &label, &status); err != nil {
			return err
		}
		if !allow(contract.Scope(id)) {
			continue
		}
		if prev != id {
			into.Add(api.ResourceHit{ID: id, Name: name, Kind: "product", Status: state}, "产品")
			prev = id
		}
		if version != "" {
			into.Add(api.ResourceHit{ID: version, Name: label, Kind: "version", ParentID: id, Parent: name, Status: status}, "产品版本")
		}
	}
	return rows.Err()
}
