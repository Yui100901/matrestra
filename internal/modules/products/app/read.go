// Package app owns software releases, feature policies and installations.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/contract"
	"github.com/Yui100901/matrestra/internal/modules/products/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

type Providers struct {
	InvalidateInstallations func(context.Context, *sql.Tx, string, []string) error
	Device                  func(context.Context, *sql.Tx, string, string) (identity.Record, error)
	Resolve                 func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Link, Unlink            func(context.Context, *sql.Tx, catalog.Link) error
}
type Service struct {
	access.Runtime
	Providers
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	out := []module.Target{}
	rows, err := tx.QueryContext(ctx, "SELECT id,revision,name FROM product_registry WHERE space_id=? ORDER BY id", space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v api.Object
		var name string
		if err := rows.Scan(&v.ID, &v.Revision, &name); err != nil {
			return nil, err
		}
		v.Scope = contract.Scope(v.ID)
		out = append(out, module.Target{Space: space, Object: v, DisplayName: name})
	}
	return out, rows.Err()
}

type scanner interface{ Scan(...any) error }

func checked(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	return err
}
func readProduct(row scanner, summary bool) (api.Product, error) {
	var p api.Product
	var data []byte
	fields := []any{&p.ID, &p.Name, &p.Revision, &p.State, &p.Minimum, &p.Grace, &data}
	if summary {
		fields = append(fields, &p.LatestPublished, &p.ActiveInstallations)
	}
	if err := row.Scan(fields...); err != nil {
		return p, checked(err)
	}
	if err := json.Unmarshal(data, &p.Features); err != nil || !domain.Features(p.Features) {
		return api.Product{}, access.ErrInvalid
	}
	return p, nil
}

// Product is for trusted composition in a caller-owned transaction.
func Product(ctx context.Context, tx *sql.Tx, space, id string) (api.Product, error) {
	return readProduct(store.Repeated(tx).QueryRowContext(ctx, `SELECT id,name,revision,state,minimum,grace,features
 FROM product_registry WHERE space_id=? AND id=?`, space, id), false)
}
func (s *Service) List(ctx context.Context) ([]api.Product, error) {
	out := []api.Product{}
	err := s.Run(ctx, "products.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "products.read")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.name,p.revision,p.state,p.minimum,p.grace,p.features,
 coalesce((SELECT r.label FROM product_releases r
   WHERE r.space_id=p.space_id AND r.product_id=p.id AND r.state='published' AND r.release_order>0
   ORDER BY r.release_order DESC LIMIT 1),''),
 (SELECT count(*) FROM product_installations i WHERE i.space_id=p.space_id AND i.product_id=p.id AND i.state='active')
 FROM product_registry p WHERE p.space_id=? ORDER BY p.name,p.id`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := readProduct(rows, true)
			if err != nil {
				return err
			}
			if allow(contract.Scope(p.ID)) {
				out = append(out, p)
			}
		}
		return rows.Err()
	})
	return out, err
}
func readRelease(row scanner) (api.Release, error) {
	var v api.Release
	err := row.Scan(&v.ID, &v.ProductID, &v.Label, &v.State, &v.ScheduledAt, &v.PublishedAt, &v.Order)
	return v, checked(err)
}
func release(ctx context.Context, tx *sql.Tx, space, product, id string) (api.Release, error) {
	return readRelease(store.Repeated(tx).QueryRowContext(ctx, `SELECT id,product_id,label,state,scheduled_at,published_at,release_order
 FROM product_releases WHERE space_id=? AND product_id=? AND id=?`, space, product, id))
}
func readInstall(row scanner) (api.Installation, error) {
	var i api.Installation
	err := row.Scan(&i.ID, &i.ProductID, &i.ReleaseID, &i.DeviceID, &i.NodeID, &i.Revision, &i.State)
	return i, checked(err)
}
func Installation(ctx context.Context, tx *sql.Tx, space, id string) (api.Installation, error) {
	return readInstall(store.Repeated(tx).QueryRowContext(ctx, `SELECT id,product_id,release_id,device_id,node_id,revision,state
 FROM product_installations WHERE space_id=? AND id=?`, space, id))
}
func detail(ctx context.Context, tx *sql.Tx, space, id string) (api.ProductDetail, error) {
	p, err := Product(ctx, tx, space, id)
	out := api.ProductDetail{Product: p, Releases: []api.Release{}, Installations: []api.Installation{}}
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,product_id,label,state,scheduled_at,published_at,release_order
 FROM product_releases WHERE space_id=? AND product_id=? ORDER BY release_order DESC,label,id`, space, id)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := readRelease(rows)
		if err != nil {
			return out, err
		}
		out.Releases = append(out.Releases, v)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	items, err := tx.QueryContext(ctx, `SELECT id,product_id,release_id,device_id,node_id,revision,state
 FROM product_installations WHERE space_id=? AND product_id=? ORDER BY id`, space, id)
	if err != nil {
		return out, err
	}
	defer items.Close()
	for items.Next() {
		i, err := readInstall(items)
		if err != nil {
			return out, err
		}
		out.Installations = append(out.Installations, i)
	}
	return out, items.Err()
}
func (s *Service) Detail(ctx context.Context, ref api.ProductRef) (api.ProductDetail, error) {
	var out api.ProductDetail
	err := s.Run(ctx, "products.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if err := s.Demand(ctx, tx, "products.read", contract.Scope(ref.ID)); err != nil {
			return err
		}
		allow, err := s.ScopeFilter(ctx, tx, "identity.read")
		if err != nil && !errors.Is(err, access.ErrDenied) {
			return err
		}
		x, err := detail(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		// Readers see the product's own instances. Following a node reference
		// requires a separate, current grant in the device module.
		for idx, i := range x.Installations {
			if allow != nil && i.State == "active" {
				n, err := s.Resolve(ctx, tx, a.Space, i.NodeID)
				if err != nil {
					return err
				}
				if allow(nodes.Scope(n.Node)) {
					continue
				}
			}
			x.Installations[idx].DeviceID = ""
			x.Installations[idx].NodeID = ""
		}
		out = x
		return nil
	})
	return out, err
}
