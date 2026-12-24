//go:build iot || rooms || complete

package host

import (
	clients "github.com/Yui100901/matrestra/internal/modules/clients/app"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
)

func clientObservations(c *clients.Service) {
	c.Latest = telemetry.Latest
	c.Journal = eventService(c.Runtime)
}
