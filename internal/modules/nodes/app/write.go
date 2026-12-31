package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type decision struct {
	Dependencies dependencies
	Change       api.NodeChange
	Impact       api.NodeImpact
	Next         api.NodeDetail
}

func sameEndpoint(a, b api.NodeEndpoint) bool {
	return a.ID == b.ID && a.Label == b.Label && a.Transport == b.Transport &&
		a.Host == b.Host && a.Port == b.Port && slices.Equal(a.Capabilities, b.Capabilities)
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.NodeChange) (decision, error) {
	x := decision{Change: c, Impact: api.NodeImpact{Breaking: []string{}}}
	var old []api.NodeEndpoint
	switch c.Action {
	case "create":
		if c.ID != "" || c.Revision != 0 {
			return x, access.ErrInvalid
		}
		if err := s.Check(ctx, tx, "nodes.create"); err != nil {
			return x, err
		}
	case "update", "retire":
		current, err := Resolve(ctx, tx, a.Space, c.ID)
		if err != nil {
			return x, err
		}
		if err := s.Demand(ctx, tx, "nodes.manage", contract.Scope(current.Node)); err != nil {
			return x, err
		}
		if current.Revision != c.Revision {
			return x, access.ErrConflict
		}
		x.Impact.Current = &current
		x.Dependencies, err = s.dependencies(ctx, tx, a.Space, c.ID)
		if err != nil {
			return x, err
		}
		x.Impact.Referenced = x.Dependencies.Links != "" || x.Dependencies.Grouped
		x.Impact.Frozen = x.Dependencies.Frozen != ""
		// A missing list cannot clear existing endpoints. On a node with
		// none, normalize an omitted list for validation and ticket binding.
		if c.Action == "update" && c.Endpoints == nil && len(current.Endpoints) == 0 {
			c.Endpoints = []api.NodeEndpoint{}
			x.Change = c
		}
		// A live membership follows the new revision. A frozen target or
		// another module's reference may still depend on the old one.
		descriptorChanged := c.Version != current.Version || !slices.EqualFunc(current.Endpoints, c.Endpoints, sameEndpoint)
		x.Impact.RequiresConfirmation = c.Action == "retire" || descriptorChanged || x.Impact.Frozen || x.Dependencies.Links != ""
		x.Impact.RequiresProof = x.Impact.RequiresConfirmation
		x.Impact.CatalogReference = x.Dependencies.Links != ""
		if x.Dependencies.Grouped {
			x.Impact.Groups, err = s.groupEffects(ctx, tx, a, c.ID)
			if err != nil {
				return x, err
			}
		}
		if c.Action == "retire" {
			if c.Name != "" || c.TypeID != "" || c.Version != 0 || len(c.Endpoints) > 0 {
				return x, access.ErrInvalid
			}
			x.Next = current
			x.Next.Revision++
			x.Next.Retired = true
			x.Next.Endpoints = []api.NodeEndpoint{}
			return x, nil
		}
		if c.TypeID != current.TypeID || c.Version < current.Version {
			return x, access.ErrInvalid
		}
		if c.Version != current.Version {
			if c.TypeID == serverTypeID {
				linked, err := s.Index.ReferencedBy(ctx, tx, a.Space, c.ID, "identity")
				if err != nil {
					return x, err
				}
				if linked {
					return x, access.ErrConflict
				}
			}
			if err := s.Check(ctx, tx, "nodes.types"); err != nil {
				return x, err
			}
		}
		if c.Name == current.Name && !descriptorChanged {
			return x, access.ErrConflict
		}
		old = current.Endpoints
	default:
		return x, access.ErrInvalid
	}
	if !domain.Name(c.Name) || c.TypeID == "" || c.Version <= 0 {
		return x, access.ErrInvalid
	}
	v, err := definition(ctx, tx, a.Space, api.TypeRef{ID: c.TypeID, Version: c.Version})
	if err != nil {
		return x, err
	}
	if !domain.Endpoints(v.Schema, old, c.Endpoints) {
		return x, access.ErrInvalid
	}
	if x.Impact.Current != nil {
		x.Impact.Breaking = domain.Breaking(x.Impact.Current.Schema, v.Schema)
	}
	x.Next = api.NodeDetail{Node: api.Node{ID: c.ID, Revision: c.Revision + 1, Name: c.Name, Kind: v.Kind, TypeID: v.ID, Version: v.Version},
		Endpoints: slices.Clone(c.Endpoints), Schema: v.Schema}
	return x, nil
}

func (s *Service) Preview(ctx context.Context, c api.NodeChange) (api.NodeImpact, error) {
	var out api.NodeImpact
	err := s.Run(ctx, "nodes.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspect(ctx, tx, a, c)
		if err != nil {
			return err
		}
		out = x.Impact
		return nil
	})
	return out, err
}

func (s *Service) Review(ctx context.Context, in api.NodeReview) (api.Ticket, error) {
	if in.Change.Action != "update" && in.Change.Action != "retire" {
		return api.Ticket{}, access.ErrInvalid
	}
	return s.Acknowledge(ctx, "nodes."+in.Change.Action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		x, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		if x.Next.Retired && x.Impact.Referenced {
			return nil, access.ErrConflict
		}
		return x, nil
	})
}

func (s *Service) Save(ctx context.Context, in api.SaveNode) (api.Node, error) {
	return s.save(ctx, in, nil)
}

func (s *Service) save(ctx context.Context, in api.SaveNode, profile *api.ServerProfile) (api.Node, error) {
	var out api.Node
	err := s.Run(ctx, "nodes.save", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		x, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		op := "nodes." + in.Change.Action
		if x.Next.Retired && x.Impact.Referenced {
			return access.ErrConflict
		}
		if x.Impact.RequiresConfirmation || in.Token != "" {
			if err := s.ConsumeImpact(ctx, tx, in.Token, op, x); err != nil {
				return err
			}
		}
		v := x.Next
		if v.ID == "" {
			v.ID, err = access.CreationID(a, op, in.RequestID)
			if err != nil {
				return err
			}
		} else if in.RequestID != "" {
			return access.ErrInvalid
		}
		if err := s.persist(ctx, tx, a.Space, &v); err != nil {
			return err
		}
		if profile != nil {
			if v.Kind != "server" {
				return access.ErrInvalid
			}
			if !v.Retired {
				if err := writeServerProfile(ctx, tx, a.Space, v.ID, *profile); err != nil {
					return err
				}
			}
		}
		out = v.Node
		return s.Audit(ctx, tx, a, op, v.ID)
	})
	if err != nil {
		return api.Node{}, err
	}
	return out, nil
}

func (s *Service) persist(ctx context.Context, tx *sql.Tx, space string, v *api.NodeDetail) error {
	if v.TypeID == serverTypeID && (v.Revision == 1 || v.Version == 2) {
		if err := ensureServerType(ctx, tx, space, v.Version); err != nil {
			return err
		}
	}
	if v.Revision == 1 {
		res, err := tx.ExecContext(ctx, `INSERT INTO node_instances(space_id,id,name,type_id,version,revision,retired)
 VALUES(?,?,?,?,?,?,0) ON CONFLICT(space_id,id) DO NOTHING`, space, v.ID, v.Name, v.TypeID, v.Version, v.Revision)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
	} else {
		res, err := tx.ExecContext(ctx, `UPDATE node_instances SET name=?,version=?,revision=?,retired=?
 WHERE space_id=? AND id=? AND revision=? AND retired=0`, v.Name, v.Version, v.Revision, v.Retired, space, v.ID, v.Revision-1)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM node_endpoints WHERE space_id=? AND node_id=?", space, v.ID); err != nil {
			return err
		}
	}
	// Reconcile this node's endpoint set. All earlier addresses and immutable
	// capability versions remain in the node's private revision history.
	for i := range v.Endpoints {
		e := &v.Endpoints[i]
		if e.ID == "" {
			e.ID = rand.Text()
		}
		raw, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO node_endpoints VALUES(?,?,?,?)", space, e.ID, v.ID, raw); err != nil {
			return err
		}
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO node_revisions(space_id,node_id,revision,detail,changed_at) VALUES(?,?,?,?,?)`,
		space, v.ID, v.Revision, data, s.Bus.Now().UnixMilli()); err != nil {
		return err
	}
	return s.Index.Put(ctx, tx, space, api.Resource{Object: object(v.Node), Name: v.Name, Owner: "nodes", Kind: v.Kind, Retired: v.Retired, UpdatedAt: s.Bus.Now().UnixMilli()})
}
