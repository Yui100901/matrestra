package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindNodes(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
	if err != nil {
		return err
	}
	return each(ctx, tx, a.Space, func(n api.Node) {
		if !allow(contract.Scope(n)) {
			return
		}
		kind, label := "node", "节点"
		if n.Kind == "server" {
			kind, label = "server", "服务器 主机 节点"
		}
		into.Add(api.ResourceHit{ID: n.ID, Name: n.Name, Kind: kind}, n.Kind, label)
	})
}

func (s *Service) FindGroups(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	items, err := s.visibleGroups(ctx, tx, a)
	if err != nil {
		return err
	}
	for _, g := range items {
		into.Add(api.ResourceHit{ID: g.ID, Name: g.Name, Kind: "group"}, "节点分组")
	}
	return nil
}
