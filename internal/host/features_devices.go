//go:build iot || rooms || mqtt || wss || sensors || resources || license || complete

package host

import (
	"context"
	"database/sql"

	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	devicehttp "github.com/Yui100901/matrestra/internal/modules/identity/http"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/go-chi/chi/v5"
)

func deviceService(ctx context.Context, rt access.Runtime, master []byte) (*devices.Service, error) {
	key, err := rt.Bus.DB.Subkey(ctx, master, devices.KeyPurpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	p := devices.Providers{Inventory: nodes.Inventory, Resolve: nodes.Resolve, Link: catalog.Link, Unlink: catalog.Unlink}
	p.OverviewSources.Inventory = nodes.ObservationInventory
	p.OverviewSources.Groups = (&nodes.Service{Runtime: rt}).VisibleGroups
	attachOverview(rt, &p.OverviewSources)
	deviceInvalidation(rt, &p)
	return devices.New(rt, p, key)
}
func mountDevices(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	master := init.master
	service, err := deviceService(ctx, rt, master)
	if err != nil {
		return err
	}
	init.related["identity"] = service.RelatedDevices
	init.search.Register("identity", service.FindDevices, "device")
	devicehttp.Mount(r, service)
	return nil
}

type deviceGrant func(context.Context, *sql.Tx, identity.Subject, device.Authorization) (device.Code, error)
