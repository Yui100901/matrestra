//go:build containers || complete

package host

import (
	"context"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/internal/host/containersteps"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	containershttp "github.com/Yui100901/matrestra/internal/modules/containers/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Registration needs neither a local Docker socket nor a running daemon.
// Each remote connection goes through the selected delivery target and SSH.
func mountContainers(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	policies, err := app.Policies(os.Getenv("MATRESTRA_CONTAINER_HOSTS"))
	if err != nil {
		return err
	}
	init.checks.snapshot("containers", configured("container_hosts", len(policies)))
	key, err := rt.Bus.DB.Subkey(ctx, init.master, app.KeyPurpose)
	if err != nil {
		return err
	}
	defer clear(key)
	d := init.ports.delivery
	s, err := app.New(rt, key, policies, d.Connect)
	if err != nil {
		return err
	}
	if err = s.RecoverImages(ctx); err != nil {
		return err
	}
	s.Delivery, s.Project, s.Vault, s.Graph = d, d.Project, d.Vault, init.ports.engine
	if ports, ok := any(init.ports).(interface{ shareContainerLogs(*app.Service) }); ok {
		ports.shareContainerLogs(s)
	}
	if err = containersteps.Install(init.ports.engine, s); err != nil {
		return err
	}
	s.Register(init.worker)
	init.search.Register("containers", s.FindContainers, "container")
	containershttp.Mount(r, s)
	return nil
}
