//go:build iot || rooms || wss || complete

package host

import (
	"context"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	channel "github.com/Yui100901/matrestra/internal/modules/wss/http"
	"github.com/Yui100901/matrestra/protocol/device"
)

func bindWSS(ctx context.Context, m *deviceMux, s *devices.Service, effect devices.Effect) error {
	if err := s.Detach(ctx, "wss", ""); err != nil {
		return err
	}
	h := channel.New()
	h.Active = func(ctx context.Context, id string) bool { return s.StreamReady(ctx, "wss", id) }
	h.Detach = func(ctx context.Context, id string) { _ = s.Detach(ctx, "wss", id) }
	h.Exchange = func(ctx context.Context, packet []byte, id, peer string, bound bool) (device.Response, error) {
		return s.ExchangeStream(ctx, packet, effect, devices.Link{Channel: "wss", ID: id, Peer: peer, Bound: bound})
	}
	m.routes[device.WSSPath] = h
	return nil
}
