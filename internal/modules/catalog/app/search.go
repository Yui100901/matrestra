package app

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Service struct{ access.Runtime }

func walk(ctx context.Context, tx *sql.Tx, space string, visit func(api.Resource)) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,name,kind,owner,project,environment,node,object_id,revision,retired
 FROM catalog_entries WHERE space_id=? ORDER BY name,id`, space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v api.Resource
		sc := &v.Scope
		if err := rows.Scan(&v.ID, &v.Name, &v.Kind, &v.Owner, &sc.Project, &sc.Environment, &sc.Node, &sc.Object, &v.Revision, &v.Retired); err != nil {
			return err
		}
		visit(v)
	}
	return rows.Err()
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	list := []module.Target{}
	err := walk(ctx, tx, space, func(v api.Resource) {
		list = append(list, module.Target{Space: space, Object: v.Object})
	})
	return list, err
}

func (s *Service) Search(ctx context.Context, q api.CatalogQuery) (api.CatalogPage, error) {
	return s.page(ctx, q, "catalog.search", "catalog.read")
}

func (s *Service) Suggest(ctx context.Context, q api.CatalogQuery) (api.CatalogPage, error) {
	q.IncludeRetired = false
	return s.page(ctx, q, "catalog.suggest", "catalog.read")
}

func (s *Service) Export(ctx context.Context, q api.CatalogQuery) (api.CatalogPage, error) {
	return s.page(ctx, q, "catalog.export", "catalog.export")
}

// Filter the stream by the member's current complete tuples first. Both the
// offset and count then operate on this same subset, including for exports.
func (s *Service) page(ctx context.Context, q api.CatalogQuery, action, point string) (api.CatalogPage, error) {
	out := api.CatalogPage{Items: []api.Resource{}}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 200 || q.Offset < 0 || utf8.RuneCountInString(q.Keyword) > 128 || q.Kind != "" && !valid(q.Kind) {
		return out, access.ErrInvalid
	}
	parts := strings.Fields(strings.ToLower(q.Keyword))
	err := s.Run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, point)
		if err != nil {
			return err
		}
		offline := map[string]bool{}
		var gateErr error
		if err := walk(ctx, tx, a.Space, func(v api.Resource) {
			if !allow(v.Scope) || v.Retired && !q.IncludeRetired || q.Kind != "" && q.Kind != v.Kind {
				return
			}
			if gateErr != nil {
				return
			}
			if _, checked := offline[v.Owner]; !checked {
				if s.Bus.Gate == nil {
					offline[v.Owner] = true
				} else {
					err := s.Bus.Gate(ctx, tx, v.Owner)
					if err != nil && !errors.Is(err, work.ErrUnavailable) {
						gateErr = err
						return
					}
					offline[v.Owner] = err != nil
				}
			}
			v.Historical = offline[v.Owner] || v.Retired
			if action == "catalog.suggest" && v.Historical {
				return
			}
			haystack := strings.ToLower(strings.Join([]string{v.ID, v.Name, v.Kind, v.Owner}, " "))
			for _, p := range parts {
				if !strings.Contains(haystack, p) {
					return
				}
			}
			if out.Total >= q.Offset && len(out.Items) < q.Limit {
				out.Items = append(out.Items, v)
			}
			out.Total++
		}); err != nil {
			return err
		}
		if gateErr != nil {
			return gateErr
		}
		if action != "catalog.suggest" {
			if err := s.profiles(ctx, tx, a.Space, &out, point == "catalog.export"); err != nil {
				return err
			}
		}
		if point == "catalog.export" {
			return s.Audit(ctx, tx, a, action, "catalog")
		}
		return nil
	})
	if err != nil {
		return api.CatalogPage{}, err
	}
	return out, nil
}
