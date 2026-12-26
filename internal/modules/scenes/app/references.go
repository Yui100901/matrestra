package app

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id,project_id,environment,revision FROM scene_instances WHERE space_id=? AND disabled=0 ORDER BY id", space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []module.Target{}
	for rows.Next() {
		var v api.SceneInstance
		if err := rows.Scan(&v.ID, &v.ProjectID, &v.Environment, &v.Revision); err != nil {
			return nil, err
		}
		out = append(out, module.Target{Space: space, Object: api.Object{ID: v.ID, Revision: v.Revision, Scope: contract.Scope(v)}})
	}
	return out, rows.Err()
}

// References is used by the project impact preview and the actual unlink.
// Disabled bindings release their links, while history keeps the old facts.
func References(ctx context.Context, tx *sql.Tx, space string, refs []string) ([]api.Scope, error) {
	out := []api.Scope{}
	for _, id := range refs {
		rows, err := tx.QueryContext(ctx, `SELECT i.id,i.project_id,i.environment
 FROM scene_references r JOIN scene_instances i ON i.space_id=r.space_id AND i.id=r.instance_id
 WHERE r.space_id=? AND r.reference=?`, space, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var instance api.SceneInstance
			if err := rows.Scan(&instance.ID, &instance.ProjectID, &instance.Environment); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, contract.Scope(instance))
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(l, r api.Scope) int { return strings.Compare(l.Object, r.Object) })
	return slices.Compact(out), nil
}
