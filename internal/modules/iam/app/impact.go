package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

// AffectedBindings is a transaction-local fence for resource owners. It
// returns no identities or role contents. Callers must authorize management
// before using it and expose only the count in their impact previews.
func (s *Service) AffectedBindings(ctx context.Context, tx *sql.Tx, space, module string, targets []api.Scope) ([]string, error) {
	out := []string{}
	if len(targets) == 0 {
		return out, nil
	}
	now := s.bus.Now().UnixMilli()
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT b.id,sc.project,sc.environment,sc.node,sc.object_id
 FROM role_bindings b JOIN binding_scopes sc ON sc.binding_id=b.id
 JOIN roles r ON r.id=b.role_id AND r.space_id=b.space_id
 JOIN role_permissions p ON p.role_id=r.id AND p.revision=r.revision
 JOIN memberships m ON m.id=b.member_id AND m.space_id=b.space_id
 WHERE b.space_id=? AND b.revoked_at IS NULL AND r.state='active' AND m.enabled=1
 AND b.starts_at<=? AND (b.ends_at=0 OR b.ends_at>?) AND instr(p.permission,?)=1
 ORDER BY b.id,sc.project,sc.environment,sc.node,sc.object_id`, space, now, now, module+".")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var sc api.Scope
		if err := rows.Scan(&id, &sc.Project, &sc.Environment, &sc.Node, &sc.Object); err != nil {
			return nil, err
		}
		if len(out) > 0 && out[len(out)-1] == id {
			continue
		}
		for _, target := range targets {
			if domain.Covers(sc, target) {
				out = append(out, id)
				break
			}
		}
	}
	return out, rows.Err()
}
