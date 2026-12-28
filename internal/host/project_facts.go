//go:build iot || rooms || delivery || containers || complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func attachProjectServers(s *projects.Service) {
	s.ServerMembers = (&nodes.Service{Runtime: s.Runtime}).ServerMembers
}

func projectFacts(ctx context.Context, tx *sql.Tx, space string, r api.Resource) (contract.Facts, error) {
	f := contract.Facts{Capability: r.Revision, Fields: []string{"summary"}}
	if r.Owner != "nodes" {
		return f, nil
	}
	n, err := nodes.Resolve(ctx, tx, space, r.ID)
	if err != nil {
		return f, err
	}
	if n.Revision != r.Revision {
		return f, access.ErrConflict
	}
	f.Capability = n.Version
	for _, v := range n.Schema.Properties {
		f.Fields = append(f.Fields, "property."+v.Key)
	}
	for _, v := range n.Schema.Actions {
		f.Fields = append(f.Fields, "action."+v.Key)
	}
	for _, v := range n.Schema.Events {
		f.Fields = append(f.Fields, "event."+v.Key)
	}
	f.GroupsDigest, err = nodes.PlacementDigest(ctx, tx, space, r.ID)
	return f, err
}
