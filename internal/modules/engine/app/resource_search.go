package app

import (
	"context"
	"database/sql"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindGraphs(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "engine.read")
	if err != nil {
		return err
	}
	return summaries(ctx, tx, a.Space, func(v api.GraphSummary) {
		if !allow(contract.Scope(v.ID)) {
			return
		}
		status := "draft"
		if v.Latest > 0 {
			status = "published"
		}
		into.Add(api.ResourceHit{ID: v.ID, Name: v.Name, Kind: "graph", Status: status}, "执行图 流程")
	})
}
