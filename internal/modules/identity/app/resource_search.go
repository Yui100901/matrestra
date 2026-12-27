package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// Route by node, just like Devices. Only issued identities have their own
// searchable identifier. Never read the device key, code or session data.
func (s *Service) FindDevices(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	allow, err := s.ScopeFilter(ctx, tx, "identity.read")
	if err != nil {
		return err
	}
	all, err := s.Inventory(ctx, tx, a.Space)
	if err != nil {
		return err
	}
	visible := map[string]api.Node{}
	for _, n := range all {
		if allow(nodes.Scope(n)) {
			visible[n.ID] = n
		}
	}
	if len(visible) == 0 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT node_id,type_id,id,state FROM device_identities WHERE space_id=?", a.Space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var node, typ, id, state string
		if err := rows.Scan(&node, &typ, &id, &state); err != nil {
			return err
		}
		if n, ok := visible[node]; ok && n.TypeID == typ {
			into.Add(api.ResourceHit{ID: id, Name: n.Name, ParentID: node, Kind: "device", Status: state}, "设备", n.Kind)
		}
	}
	return rows.Err()
}
