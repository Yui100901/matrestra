//go:build flows || projects

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
)

func attachProjectServers(_ *projects.Service) {}

func projectFacts(_ context.Context, _ *sql.Tx, _ string, r api.Resource) (contract.Facts, error) {
	return contract.Facts{Capability: r.Revision, Fields: []string{"summary"}}, nil
}
