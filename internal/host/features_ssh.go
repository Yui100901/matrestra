//go:build delivery || containers || ops || ssh || complete

package host

import (
	"context"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
	"os"

	"github.com/go-chi/chi/v5"

	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	sshhttp "github.com/Yui100901/matrestra/internal/modules/ssh/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func sshService(ctx context.Context, rt access.Runtime, master []byte) (*sshapp.Service, error) {
	vault, err := vaultService(ctx, rt, master)
	if err != nil {
		return nil, err
	}
	registry := &nodes.Service{Runtime: rt}
	return &sshapp.Service{Runtime: rt, Resolve: nodes.Resolve, Inventory: nodes.Inventory, Vault: vault, InspectionGroup: registry.InspectionGroup}, nil
}
func mountSSH(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	master := init.master
	svc, err := sshService(ctx, rt, master)
	if err != nil {
		return err
	}
	svc.Protected, err = hostpolicy.Hosts(os.Getenv("MATRESTRA_DEPLOY_HOSTS"), nil)
	if err != nil {
		return err
	}
	attachSSHMaintenance(svc)
	attachSSHDelivery(svc)
	if p, ok := any(init.ports).(interface{ bindMountSources(*sshapp.Service) }); ok {
		p.bindMountSources(svc)
	}
	if p, ok := any(init.ports).(interface{ bindUnitLocation(*sshapp.Service) }); ok {
		p.bindUnitLocation(svc)
	}
	svc.RegisterMetrics(init.worker)
	if init.credentialSources != nil && init.credentialChecks != nil {
		init.credentialSources["ssh"] = svc.CredentialConsumers
		init.credentialChecks["ssh"] = svc.VerifyCredentialConsumer
	}
	sshhttp.Mount(r, svc)
	return nil
}
