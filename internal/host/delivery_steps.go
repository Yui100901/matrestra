//go:build delivery || complete

package host

import (
	"context"
	"database/sql"
	"os"

	"github.com/Yui100901/matrestra/api"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	specs "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
)

type buildStep struct{ service *delivery.Service }

func (b buildStep) Authorize(ctx context.Context, tx *sql.Tx, op graphs.Operation) error {
	return b.service.AuthorizeBuild(ctx, tx, op.Task)
}
func buildOutcome(v api.BuildResult, err error) (domain.Result, error) {
	return domain.Result{Status: v.Status, Outputs: delivery.BuildOutputs(v)}, err
}
func (b buildStep) Execute(ctx context.Context, op graphs.Operation) (domain.Result, error) {
	return buildOutcome(b.service.RunBuild(ctx, op.Task))
}
func (b buildStep) Lookup(ctx context.Context, op graphs.Operation) (domain.Result, error) {
	return buildOutcome(b.service.LookupBuild(ctx, op.Task))
}

func attachDelivery(ctx context.Context, s *delivery.Service, init startup) error {
	builders, err := specs.Builders(os.Getenv("MATRESTRA_BUILD_HOSTS"))
	if err != nil {
		return err
	}
	client, err := sshService(ctx, s.Runtime, init.master)
	if err != nil {
		return err
	}
	s.Machines = delivery.Machines{Use: projectService(s.Runtime).RequireUse, Freeze: client.Freeze, Connect: client.Connect, Builders: builders}
	return init.ports.engine.Install(graphs.Provider{Spec: specs.Shell(), Handler: buildStep{s}})
}
