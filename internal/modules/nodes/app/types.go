// Package app owns node releases, endpoint bindings and local revisions.
package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Assembly injects a transaction-scoped catalog adapter. No module reads
// another owner's tables, including when validating incoming references.
type Index struct {
	ReferencedBy    func(context.Context, *sql.Tx, string, string, string) (bool, error)
	Put             func(context.Context, *sql.Tx, string, api.Resource) error
	ReferenceDigest func(context.Context, *sql.Tx, string, string) (string, error)
}
type Service struct {
	access.Runtime
	Index Index
}

func decodeType(row interface{ Scan(...any) error }) (api.NodeType, error) {
	var v api.NodeType
	var raw []byte
	err := row.Scan(&v.ID, &v.Kind, &v.Name, &v.Version, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return v, access.ErrDenied
	}
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(raw, &v.Schema); err != nil {
		return api.NodeType{}, err
	}
	return v, nil
}

func definition(ctx context.Context, tx *sql.Tx, space string, ref api.TypeRef) (api.NodeType, error) {
	if ref.ID == serverTypeID {
		v := serverType(ref.Version)
		if ref.Version != 1 && ref.Version != 2 {
			return api.NodeType{}, access.ErrDenied
		}
		return v, nil
	}
	return decodeType(tx.QueryRowContext(ctx, `SELECT t.id,t.kind,r.name,r.version,r.definition
 FROM node_types t JOIN node_releases r ON r.space_id=t.space_id AND r.type_id=t.id
 WHERE t.space_id=? AND t.id=? AND r.version=?`, space, ref.ID, ref.Version))
}

// TypeVersion resolves an immutable published schema for authorized host adapters.
func TypeVersion(ctx context.Context, tx *sql.Tx, space string, ref api.TypeRef) (api.NodeType, error) {
	return definition(ctx, tx, space, ref)
}

func (s *Service) Types(ctx context.Context) ([]api.NodeType, error) {
	list := []api.NodeType{}
	err := s.LocalRead(ctx, "nodes.types", "nodes.types", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		rows, err := tx.QueryContext(ctx, `SELECT t.id,t.kind,r.name,r.version,r.definition
 FROM node_types t JOIN node_releases r ON r.space_id=t.space_id AND r.type_id=t.id AND r.version=t.version
 WHERE t.space_id=? AND t.id<>? ORDER BY t.name,t.id`, a.Space, serverTypeID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := decodeType(rows)
			if err != nil {
				return err
			}
			list = append(list, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return append(list, serverType(2)), nil
}

func (s *Service) Version(ctx context.Context, in api.TypeRef) (api.NodeType, error) {
	var out api.NodeType
	err := s.Run(ctx, "nodes.version", "nodes.types", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = definition(ctx, tx, a.Space, in)
		return err
	})
	return out, err
}

func typeImpact(ctx context.Context, tx *sql.Tx, space string, in api.NodeType) (api.TypeImpact, error) {
	out := api.TypeImpact{NextVersion: 1, Breaking: []string{}}
	if in.Builtin || in.ID == serverTypeID || !domain.Definition(in) || (in.ID == "") != (in.Version == 0) || in.Version < 0 {
		return out, access.ErrInvalid
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM node_types WHERE space_id=? AND name=? AND id<>?", space, in.Name, in.ID).Scan(&n); err != nil {
		return out, err
	}
	if n != 0 {
		return out, access.ErrConflict
	}
	if in.ID == "" {
		return out, nil
	}
	old, err := decodeType(tx.QueryRowContext(ctx, `SELECT t.id,t.kind,r.name,r.version,r.definition
 FROM node_types t JOIN node_releases r ON r.space_id=t.space_id AND r.type_id=t.id AND r.version=t.version
 WHERE t.space_id=? AND t.id=?`, space, in.ID))
	if err != nil {
		return out, err
	}
	if old.Version != in.Version || old.Kind != in.Kind {
		return out, access.ErrConflict
	}
	out.NextVersion = old.Version + 1
	out.Breaking = domain.Breaking(old.Schema, in.Schema)
	return out, nil
}

func (s *Service) Compare(ctx context.Context, in api.NodeType) (api.TypeImpact, error) {
	var out api.TypeImpact
	err := s.Run(ctx, "nodes.compare", "nodes.define", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = typeImpact(ctx, tx, a.Space, in)
		return err
	})
	return out, err
}

func (s *Service) Publish(ctx context.Context, in api.PublishNodeType) (api.NodeType, error) {
	v := in.Definition
	err := s.Run(ctx, "nodes.publish", "nodes.define", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		impact, err := typeImpact(ctx, tx, a.Space, v)
		if err != nil {
			return err
		}
		if !slices.Equal(in.Reviewed, impact.Breaking) {
			return access.ErrConflict
		}
		v.Version = impact.NextVersion
		if v.ID == "" {
			v.ID = rand.Text()
			_, err = tx.ExecContext(ctx, `INSERT INTO node_types(space_id,id,kind,name,version) VALUES(?,?,?,?,?)`, a.Space, v.ID, v.Kind, v.Name, v.Version)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE node_types SET name=?,version=? WHERE space_id=? AND id=?", v.Name, v.Version, a.Space, v.ID)
		}
		if err != nil {
			return err
		}
		data, err := json.Marshal(v.Schema)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO node_releases(space_id,type_id,version,name,definition,published_at)
 VALUES(?,?,?,?,?,?)`, a.Space, v.ID, v.Version, v.Name, data, s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "nodes.publish", v.ID)
	})
	if err != nil {
		return api.NodeType{}, err
	}
	return v, nil
}
