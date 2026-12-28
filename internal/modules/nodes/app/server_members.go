package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ServerMembers uses the same whole-group grant as the directory. A caller
// cannot select an unseen member by supplying its ID or an old revision.
func (s *Service) ServerMembers(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ServerProjectQuery) ([]api.NodePlacement, error) {
	if (in.ServerID == "") == (in.GroupID == "") || in.Revision < 1 {
		return nil, access.ErrInvalid
	}
	if err := s.Bus.Require(ctx, tx, "nodes"); err != nil {
		return nil, access.ErrDenied
	}
	if in.GroupID != "" {
		g, err := s.InspectionGroup(ctx, tx, a, in.GroupID)
		if err != nil {
			return nil, err
		}
		if !g.Servers {
			return nil, access.ErrDenied
		}
		if g.Revision != in.Revision {
			return nil, access.ErrConflict
		}
		return g.Members, nil
	}
	if err := s.Background(ctx, tx, a, "nodes.read", contract.Scope(api.Node{ID: in.ServerID, Kind: "server"})); err != nil {
		return nil, err
	}
	n, err := Resolve(ctx, tx, a.Space, in.ServerID)
	if err != nil {
		return nil, err
	}
	if n.ID != in.ServerID || n.Kind != "server" || n.Retired {
		return nil, access.ErrDenied
	}
	if n.Revision != in.Revision {
		return nil, access.ErrConflict
	}
	return []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}, nil
}
