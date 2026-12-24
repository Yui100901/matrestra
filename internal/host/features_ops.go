//go:build ops || complete

package host

import (
	"context"
	"os"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	opshttp "github.com/Yui100901/matrestra/internal/modules/ops/http"
	opsrunner "github.com/Yui100901/matrestra/internal/modules/ops/runner"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/ssh"
)

func opsService(ctx context.Context, rt access.Runtime, init startup, c opsrunner.Config) (*ops.Service, error) {
	remote, err := sshService(ctx, rt, init.master)
	if err != nil {
		return nil, err
	}
	monitor := &services.Service{Runtime: rt}
	s := &ops.Service{Runtime: rt, Freeze: remote.Freeze, Resolve: nodes.Resolve, Impact: monitor.Impact, Commands: c.Names(), Lifecycle: c.Lifecycle, ConfigVersion: c.Version()}
	s.Invoke = func(ctx context.Context, v ops.Call, guard ops.Guard) (api.OpsResult, error) {
		var result api.OpsResult
		err := remote.Connect(ctx, v.Actor, v.Target, guard, func(client *ssh.Client) error {
			var err error
			result, err = c.Invoke(client, v)
			return err
		})
		return result, err
	}
	return s, nil
}
func mountOps(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	c, err := opsrunner.New(os.Getenv("MATRESTRA_OPS_ROOT"), os.Getenv("MATRESTRA_OPS_COMMANDS"), os.Getenv("MATRESTRA_OPS_LIFECYCLE") == "1")
	if err != nil {
		return err
	}
	s, err := opsService(ctx, rt, init, c)
	if err != nil {
		return err
	}
	s.Register(init.worker)
	opshttp.Mount(r, s)
	return nil
}
