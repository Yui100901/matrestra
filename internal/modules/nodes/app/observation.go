package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
)

// ObservationInventory is for trusted adapters. Return the schema pinned by
// each live node, never endpoint details. Callers still authorize every scope.
func ObservationInventory(ctx context.Context, tx *sql.Tx, space string) ([]api.NodeDetail, error) {
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.name,n.type_id,t.kind,n.version,n.revision,r.definition
 FROM node_instances n JOIN node_types t ON t.space_id=n.space_id AND t.id=n.type_id
 JOIN node_releases r ON r.space_id=n.space_id AND r.type_id=n.type_id AND r.version=n.version
 WHERE n.space_id=? AND n.retired=0 ORDER BY n.name,n.id`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type release struct {
		id      string
		version int64
	}
	schemas := map[release]api.NodeSchema{}
	var all []api.NodeDetail
	for rows.Next() {
		var n api.NodeDetail
		var raw []byte
		if err := rows.Scan(&n.ID, &n.Name, &n.TypeID, &n.Kind, &n.Version, &n.Revision, &raw); err != nil {
			return nil, err
		}
		key := release{n.TypeID, n.Version}
		schema, ok := schemas[key]
		if !ok {
			if err := json.Unmarshal(raw, &schema); err != nil {
				return nil, err
			}
			schemas[key] = schema
		}
		n.Schema = schema
		all = append(all, n)
	}
	return all, rows.Err()
}
