package app

import (
	"context"
	"database/sql"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func (s *Service) FindScenes(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "scenes.read")
	if err != nil {
		return err
	}
	names, err := into.Parents("projects")
	if err != nil || len(names) == 0 {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,project_id,environment,json_extract(CAST(body AS TEXT),'$.View.name')
 FROM scene_instances WHERE space_id=? AND disabled=0`, a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v api.SceneInstance
		if err := rows.Scan(&v.ID, &v.ProjectID, &v.Environment, &v.Name); err != nil {
			return err
		}
		if name, ok := names[v.ProjectID]; ok && allow(contract.Scope(v)) {
			into.Add(api.ResourceHit{ID: v.ID, Name: v.Name, Kind: "scene", ParentID: v.ProjectID, Parent: name}, "场景")
		}
	}
	return rows.Err()
}
