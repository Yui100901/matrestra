//go:build iot || rooms || complete

package host

import (
	clients "github.com/Yui100901/matrestra/internal/modules/clients/app"
	identities "github.com/Yui100901/matrestra/internal/modules/identity/app"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
)

func clientObservations(c *clients.Service) {
	c.Generation = identities.Generation
	c.CurrentProperty = telemetry.CurrentProperty
	c.Journal = eventService(c.Runtime)
}
