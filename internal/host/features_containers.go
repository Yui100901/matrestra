//go:build containers || complete

package host

import (
	"context"
	"database/sql"
	"os"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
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
	if init.spaceChecks != nil {
		init.spaceChecks["containers"] = func(ctx context.Context, tx *sql.Tx, space string) ([]api.ModuleCheck, error) {
			var n int
			if err := tx.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM containers_hosts WHERE space_id=?1)+(SELECT COUNT(*) FROM containers_servers WHERE space_id=?1 AND enabled=1)", space).Scan(&n); err != nil {
				return nil, err
			}
			for _, p := range policies {
				if p.Space == space {
					n++
				}
			}
			return []api.ModuleCheck{configured("container_hosts", n)}, nil
		}
	}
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
	if init.backups != nil {
		init.backups.Sources = append(init.backups.Sources, s.SnapshotFiles)
	}
	s.Delivery, s.Project, s.Vault, s.Graph = d, d.Project, d.Vault, init.ports.engine
	d.Versions = s
	s.Freeze = d.Freeze
	// A reduced installation can only rule out historical service bindings
	// when the log source schema is absent. Full assemblies install an
	// in-process selector reader below, even when collection is disabled.
	s.ContainerSelectors = func(ctx context.Context, tx *sql.Tx, _, _ string) ([]string, error) {
		var stored bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='log_sources')").Scan(&stored); err != nil || stored {
			return nil, access.ErrDenied
		}
		return nil, nil
	}
	if ports, ok := any(init.ports).(interface{ shareArchiveDestination(*app.Service) }); ok {
		ports.shareArchiveDestination(s)
	}
	if ports, ok := any(init.ports).(interface{ shareContainerLogs(*app.Service) }); ok {
		ports.shareContainerLogs(s)
	}
	if err = containersteps.Install(init.ports.engine, s); err != nil {
		return err
	}
	s.Register(init.worker)
	if init.credentialSources != nil {
		init.credentialSources["containers"] = s.CredentialConsumers
	}
	init.search.Register("containers", s.FindContainers, "container")
	containershttp.Mount(r, s)
	return nil
}
