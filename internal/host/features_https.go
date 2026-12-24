//go:build iot || rooms || sensors || resources || license || complete

package host

import (
	"context"

	channel "github.com/Yui100901/matrestra/internal/modules/https/http"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/protocol/device"
)

func bindHTTPS(_ context.Context, m *deviceMux, s *devices.Service, effect devices.Effect) error {
	m.routes[device.HTTPSPath] = channel.New(func(ctx context.Context, packet []byte) (device.Response, error) {
		return s.ExchangeHTTPS(ctx, packet, effect)
	})
	return nil
}
