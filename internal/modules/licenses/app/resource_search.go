package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/licenses/domain"
	products "github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindLicenses(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "licenses.read")
	if err != nil {
		return err
	}
	// License readers already have the product ID. Only a product grant
	// allows its name to participate in matches. Never index keys or hints.
	names, err := into.Parents("products")
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,product_id,status,activated_at,expires_at FROM license_registry
 WHERE space_id=? AND status!='cleaned' AND archived_at=0`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	now := s.Bus.Now().UnixMilli()
	for rows.Next() {
		var v api.License
		if err := rows.Scan(&v.ID, &v.ProductID, &v.State, &v.ActivatedAt, &v.ExpiresAt); err != nil {
			return err
		}
		if allow(products.Scope(v.ProductID)) {
			into.Add(api.ResourceHit{ID: v.ID, Kind: "license", Name: "商业许可", ParentID: v.ProductID, Parent: names[v.ProductID], Status: domain.State(v, now)}, "授权")
		}
	}
	return rows.Err()
}
