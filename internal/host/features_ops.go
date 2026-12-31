//go:build ops || complete

package host

import (
	"context"
	"database/sql"
	"os"

	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	opshttp "github.com/Yui100901/matrestra/internal/modules/ops/http"
	opsrunner "github.com/Yui100901/matrestra/internal/modules/ops/runner"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/ssh"
)

func opsService(ctx context.Context, rt access.Runtime, init startup, c opsrunner.Config) (*ops.Service, error) {
	remote, err := sshService(ctx, rt, init.master)
	if err != nil {
		return nil, err
	}
	monitor := &services.Service{Runtime: rt}
	s := &ops.Service{Runtime: rt, Freeze: remote.Freeze, Resolve: nodes.Resolve, Impact: monitor.Impact, Commands: c.Names(), Catalog: c.Catalog(), Lifecycle: c.Lifecycle, ConfigVersion: c.Version(), BaseRoot: c.Root}
	groups := &nodes.Service{Runtime: rt}
	s.Servers = nodes.ServersInTx
	s.RequireTargets, s.CheckFrozen, s.Candidate = groups.RequireTargets, groups.CheckFrozen, remote.Candidate
	s.Trusted = remote.TrustedBinding
	hosts, err := hostpolicy.Hosts(os.Getenv("MATRESTRA_DEPLOY_HOSTS"), nil)
	if err != nil {
		return nil, err
	}
	remote.Protected = hosts
	s.ProtectAgent = remote.ProtectAgent
	if ports, ok := any(&featurePorts{}).(interface{ attachAgent(*ops.Service) }); ok {
		ports.attachAgent(s)
	}
	init.checks.snapshot("ops", configured("ops_commands", len(c.Commands)),
		api.ModuleCheck{Code: "ops_root", Ready: os.Getenv("MATRESTRA_OPS_ROOT") != ""},
		api.ModuleCheck{Code: "ops_lifecycle", Ready: c.Lifecycle})
	if init.spaceChecks != nil {
		init.spaceChecks["ops"] = func(ctx context.Context, tx *sql.Tx, space string) ([]api.ModuleCheck, error) {
			roles, err := hostpolicy.List(ctx, tx, space)
			if err != nil {
				return nil, err
			}
			n := 0
			for _, h := range hosts {
				if h.Space == space {
					n++
				}
			}
			for _, r := range roles {
				if r.Stage != "" {
					n++
				}
			}
			policies, err := s.PolicyCount(ctx, tx, space)
			if err != nil {
				return nil, err
			}
			return []api.ModuleCheck{configured("ops_host_policies", n), configured("ops_server_policies", policies)}, nil
		}
	}
	s.Protect = func(ctx context.Context, tx *sql.Tx, t contract.Target, kind string) error {
		return hostpolicy.CheckOperation(ctx, tx, hosts, t.Binding.Trusted.Fingerprint, kind)
	}
	s.Invoke = func(ctx context.Context, v ops.Call, guard ops.Guard) (api.OpsResult, error) {
		var result api.OpsResult
		err := remote.Connect(ctx, v.Actor, v.Target, guard, func(client *ssh.Client) error {
			var err error
			session := sshexec.Session{Client: client, Recheck: func() error { return rt.Bus.DB.Write(ctx, guard) }}
			result, err = c.Invoke(session, v)
			return err
		})
		return result, err
	}
	return s, nil
}
func opsConfiguration() (opsrunner.Config, error) {
	return opsrunner.New(os.Getenv("MATRESTRA_OPS_ROOT"), os.Getenv("MATRESTRA_OPS_COMMANDS"), os.Getenv("MATRESTRA_OPS_LIFECYCLE") == "1")
}

func mountOps(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	c, err := opsConfiguration()
	if err != nil {
		return err
	}
	s, err := opsService(ctx, rt, init, c)
	if err != nil {
		return err
	}
	if ports, ok := any(init.ports).(interface{ shareOps(*ops.Service) }); ok {
		ports.shareOps(s)
	}
	s.Register(init.worker)
	init.search.Register("ops", s.FindPlans, "plan")
	opshttp.Mount(r, s)
	return nil
}
