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
	"github.com/Yui100901/matrestra/internal/platform/search"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Service struct {
	access.Runtime
	Related map[string]func(context.Context, *sql.Tx, access.Subject, api.Resource) ([]api.CatalogRelation, error)
}

func walk(ctx context.Context, tx *sql.Tx, space string, visit func(api.Resource)) error {
	return walkPage(ctx, tx, space, false, func(v api.Resource, _ string) { visit(v) })
}

func walkPage(ctx context.Context, tx *sql.Tx, space string, fields bool, visit func(api.Resource, string)) error {
	var rows *sql.Rows
	var err error
	if fields {
		rows, err = tx.QueryContext(ctx, `SELECT id,name,kind,owner,project,environment,node,object_id,revision,retired,updated_at,
 COALESCE((SELECT properties FROM catalog_profiles p WHERE p.space_id=e.space_id AND p.id=e.id),'')
 FROM catalog_entries e WHERE space_id=? ORDER BY name,id`, space)
	} else {
		rows, err = tx.QueryContext(ctx, `SELECT id,name,kind,owner,project,environment,node,object_id,revision,retired,updated_at,''
 FROM catalog_entries WHERE space_id=? ORDER BY name,id`, space)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v api.Resource
		var data string
		sc := &v.Scope
		if err := rows.Scan(&v.ID, &v.Name, &v.Kind, &v.Owner, &sc.Project, &sc.Environment, &sc.Node, &sc.Object, &v.Revision, &v.Retired, &v.UpdatedAt, &data); err != nil {
			return err
		}
		visit(v, data)
	}
	return rows.Err()
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	list := []module.Target{}
	err := walk(ctx, tx, space, func(v api.Resource) {
		target := module.Target{Space: space, Object: v.Object}
		if !v.Retired {
			target.ProjectionOwner, target.ProjectionKind = v.Owner, v.Kind
			// Device names are resolved against the live node by IAM.
			if v.Owner != "nodes" {
				target.DisplayName = v.Name
			}
		}
		list = append(list, target)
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
	if q.ID != "" && (action != "catalog.search" || !valid(q.ID) || q.Offset != 0) {
		return out, access.ErrInvalid
	}
	if q.Limit < 1 || q.Limit > 200 || q.Offset < 0 || utf8.RuneCountInString(q.Keyword) > 128 || q.Kind != "" && !valid(q.Kind) {
		return out, access.ErrInvalid
	}
	parts := search.Terms(q.Keyword)
	err := s.Run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, point)
		if err != nil {
			return err
		}
		conditions, err := criteria(ctx, tx, a.Space, q.Conditions)
		if err != nil {
			return err
		}
		offline := map[string]bool{}
		var gateErr error
		if err := walkPage(ctx, tx, a.Space, len(conditions) > 0, func(v api.Resource, data string) {
			if !allow(v.Scope) || q.ID != "" && q.ID != v.ID || v.Retired && !q.IncludeRetired || q.Kind != "" && q.Kind != v.Kind {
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
			if !search.Includes(strings.Join([]string{v.ID, v.Name, v.Kind, v.Owner}, " "), parts) {
				return
			}
			if len(conditions) > 0 {
				ok, err := matches(data, conditions)
				if err != nil {
					gateErr = err
					return
				}
				if !ok {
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
		if q.ID != "" && len(out.Items) == 1 && !out.Items[0].Historical {
			return s.destinations(ctx, tx, a, &out)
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
