//go:build sensors || resources || license || complete

package host

import (
	"context"
	"net"
	"net/http"

	channel "github.com/Yui100901/matrestra/internal/modules/https/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/protocol/device"
)

func openDeviceHTTPS(ctx context.Context, c config.Config, rt access.Runtime, master []byte) (net.Listener, http.Handler, error) {
	identities, err := deviceService(ctx, rt, master)
	if err != nil {
		return nil, nil, err
	}
	effect, err := deviceOperations(ctx, rt, master, identities)
	if err != nil {
		return nil, nil, err
	}
	ln, err := channel.Listen(c)
	if err != nil {
		return nil, nil, err
	}
	return ln, channel.New(func(ctx context.Context, packet []byte) (device.Response, error) {
		return identities.ExchangeHTTPS(ctx, packet, effect)
	}), nil
}
