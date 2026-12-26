package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// A directory reader may not have the owning module's read grant. Such a
// result can point only to the catalog. Tags add keywords, never values.
func (s *Service) FindResources(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "catalog.read")
	if err != nil {
		return err
	}
	d, err := schema(ctx, tx, a.Space)
	if err != nil {
		return err
	}
	tags := map[string]string{}
	for _, f := range d.Fields {
		if f.Type == "tag" {
			tags[f.ID] = f.Name
		}
	}
	active := map[string]bool{}
	var failure error
	err = walkPage(ctx, tx, a.Space, len(tags) > 0, func(v api.Resource, data string) {
		if failure != nil || v.Retired || !allow(v.Scope) {
			return
		}
		if _, ok := active[v.Owner]; !ok {
			e := s.Bus.Require(ctx, tx, v.Owner)
			if e != nil && !errors.Is(e, work.ErrUnavailable) {
				failure = e
				return
			}
			active[v.Owner] = e == nil
		}
		if !active[v.Owner] {
			return
		}
		kind, label := "resource", "目录资源"
		switch v.Owner {
		case "nodes":
			kind, label = "node", "节点"
			if v.Kind == "server" {
				kind, label = "server", "服务器 主机 节点"
			}
		case "services":
			kind, label = "service", "服务"
		}
		aliases := []string{label, v.Kind}
		if data != "" {
			var values []api.CatalogValue
			if err := json.Unmarshal([]byte(data), &values); err != nil {
				failure = err
				return
			}
			for _, p := range values {
				if name := tags[p.Field]; name != "" && p.Value == "true" {
					aliases = append(aliases, name)
				}
			}
		}
		into.Add(api.ResourceHit{ID: v.ID, Name: v.Name, Kind: kind, Catalog: true}, aliases...)
	})
	if err != nil {
		return err
	}
	return failure
}
