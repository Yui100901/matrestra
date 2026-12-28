package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func each(ctx context.Context, tx *sql.Tx, space string, visit func(api.Node)) error {
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.name,n.type_id,t.kind,n.version,n.revision
 FROM node_instances n JOIN node_types t ON t.space_id=n.space_id AND t.id=n.type_id
 WHERE n.space_id=? AND n.retired=0 ORDER BY n.name,n.id`, space)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v api.Node
		if err := rows.Scan(&v.ID, &v.Name, &v.TypeID, &v.Kind, &v.Version, &v.Revision); err != nil {
			return err
		}
		visit(v)
	}
	return rows.Err()
}

// Inventory is a trusted host adapter. Consumers must check their own
// permission against the canonical node scope before returning any fields.
func Inventory(ctx context.Context, tx *sql.Tx, space string) ([]api.Node, error) {
	out := []api.Node{}
	err := each(ctx, tx, space, func(n api.Node) { out = append(out, n) })
	return out, err
}

func Targets(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
	list := []module.Target{}
	err := each(ctx, tx, space, func(v api.Node) {
		list = append(list, module.Target{Space: space, Object: object(v), DisplayName: v.Name})
	})
	return list, err
}

func object(v api.Node) api.Object {
	return api.Object{ID: v.ID, Scope: contract.Scope(v), Revision: v.Revision}
}

func (s *Service) List(ctx context.Context) ([]api.Node, error) {
	out := []api.Node{}
	err := s.LocalRead(ctx, "nodes.list", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		return each(ctx, tx, a.Space, func(v api.Node) {
			if allow(contract.Scope(v)) {
				out = append(out, v)
			}
		})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Resolve is for trusted adapters after admission. The caller must check
// its own permission on the canonical node, never client-supplied facts.
func Resolve(ctx context.Context, tx *sql.Tx, space, id string) (api.NodeDetail, error) {
	var v api.NodeDetail
	var data []byte
	err := store.Repeated(tx).QueryRowContext(ctx, `SELECT r.detail FROM node_instances n JOIN node_revisions r
 ON r.space_id=n.space_id AND r.node_id=n.id AND r.revision=n.revision
 WHERE n.space_id=? AND n.id=? AND n.retired=0`, space, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return v, access.ErrDenied
	}
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return api.NodeDetail{}, err
	}
	if v.ID != id || v.Retired {
		return api.NodeDetail{}, access.ErrDenied
	}
	return v, nil
}

func (s *Service) Detail(ctx context.Context, ref api.NodeRef) (api.NodeDetail, error) {
	var out api.NodeDetail
	err := s.LocalRead(ctx, "nodes.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, err := Resolve(ctx, tx, a.Space, ref.ID)
		if err != nil {
			return err
		}
		if err := s.Demand(ctx, tx, "nodes.read", contract.Scope(v.Node)); err != nil {
			return err
		}
		out = v
		return nil
	})
	if err != nil {
		return api.NodeDetail{}, err
	}
	return out, nil
}
