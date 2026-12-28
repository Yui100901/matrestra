//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"os"

	"github.com/Yui100901/matrestra/api"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	specs "github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type buildStep struct{ service *delivery.Service }

func (b buildStep) CheckOutputs(ctx context.Context, tx *sql.Tx, a access.Subject, n api.GraphNode, uses []contract.OutputUse) []api.GraphIssue {
	return b.service.CheckBuildOutputs(ctx, tx, a, n, uses)
}
func (b buildStep) Authorize(ctx context.Context, tx *sql.Tx, op graphs.Operation) error {
	return b.service.AuthorizeBuild(ctx, tx, op.Task)
}
func buildOutcome(v api.BuildResult, err error) (domain.Result, error) {
	return domain.Result{Status: v.Status, Outputs: delivery.BuildOutputs(v)}, err
}
func (b buildStep) Execute(ctx context.Context, op graphs.Operation) (domain.Result, error) {
	v, err := b.service.RunBuild(ctx, op.Task)
	r, err := buildOutcome(v, err)
	// A lookup (including lease recovery) is deliberately never a retry signal.
	r.TemporaryFailure = err == nil && op.RetryExit75 && v.ID == op.Job.ID && v.FinishedAt > 0 &&
		v.Status == "failed" && v.Exit == 75 && len(v.Artifacts) == 0
	return r, err
}
func (b buildStep) Lookup(ctx context.Context, op graphs.Operation) (domain.Result, error) {
	return buildOutcome(b.service.LookupBuild(ctx, op.Task))
}

func attachDelivery(ctx context.Context, s *delivery.Service, init startup) error {
	builders, err := specs.Builders(os.Getenv("MATRESTRA_BUILD_HOSTS"))
	if err != nil {
		return err
	}
	hosts, err := specs.Hosts(os.Getenv("MATRESTRA_DEPLOY_HOSTS"), builders)
	if err != nil {
		return err
	}
	client, err := sshService(ctx, s.Runtime, init.master)
	if err != nil {
		return err
	}
	s.Machines = delivery.Machines{Use: projectService(s.Runtime).RequireUse, Freeze: client.Freeze, Connect: client.Connect, Builders: builders, Hosts: hosts}
	return init.ports.engine.Install(graphs.Provider{Spec: specs.Shell(), Handler: buildStep{s}}, graphs.Provider{Spec: specs.Deploy(), Handler: deployStep{s}})
}

type deployStep struct{ service *delivery.Service }

func (d deployStep) RetryDeployment(ctx context.Context, tx *sql.Tx, t contract.Task, peers []string) (api.Deployment, error) {
	return d.service.RetryDeployment(ctx, tx, t, peers)
}

func (d deployStep) RetryCandidate(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.DeployRetryRef, peers []string) bool {
	return d.service.RetryCandidate(ctx, tx, a, ref, peers)
}

func (d deployStep) Authorize(ctx context.Context, tx *sql.Tx, op graphs.Operation) error {
	return d.service.AuthorizeDeploy(ctx, tx, op.Task)
}
func deploymentOutcome(v api.Deployment, err error) (domain.Result, error) {
	r := domain.Result{Status: v.Status}
	if v.Status == "success" {
		r.Outputs = []api.GraphValue{{Name: "deployment", Value: v.ID}}
	}
	return r, err
}
func (d deployStep) Execute(ctx context.Context, op graphs.Operation) (domain.Result, error) {
	return deploymentOutcome(d.service.RunDeploy(ctx, op.Task))
}
func (d deployStep) Lookup(ctx context.Context, op graphs.Operation) (domain.Result, error) {
	return deploymentOutcome(d.service.LookupDeploy(ctx, op.Task))
}
