//go:build iot || rooms || wss || sensors || resources || license || complete

package host

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/tlsport"
)

type deviceMux struct {
	routes map[string]http.Handler
	stop   func()
}

func (m *deviceMux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if h := m.routes[r.RequestURI]; h != nil {
		h.ServeHTTP(w, r)
		return
	}
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusNotFound)
}
func (m *deviceMux) Close() error {
	if m.stop != nil {
		m.stop()
	}
	var err error
	for _, h := range m.routes {
		if c, ok := h.(io.Closer); ok {
			err = errors.Join(err, c.Close())
		}
	}
	return err
}

type binder func(context.Context, *deviceMux, *devices.Service, devices.Effect) error

func openDeviceTLS(adapters ...binder) featureGateway {
	return func(ctx context.Context, c config.Config, rt access.Runtime, master []byte, options ...brokerOptions) (net.Listener, http.Handler, error) {
		identities, err := deviceService(ctx, rt, master)
		if err != nil {
			return nil, nil, err
		}
		effect, err := deviceOperations(ctx, rt, master, identities)
		if err != nil {
			return nil, nil, err
		}
		var ln net.Listener
		if len(options) == 0 {
			ln, err = tlsport.Listen(c)
			if err != nil {
				return nil, nil, err
			}
		}
		m := &deviceMux{routes: map[string]http.Handler{}}
		for _, bind := range adapters {
			if err := bind(ctx, m, identities, effect); err != nil {
				if ln != nil {
					ln.Close()
				}
				m.Close()
				return nil, nil, err
			}
		}
		if len(options) > 0 {
			if _, err := manageDeviceTLS(ctx, c, rt, master, m, options[0]); err != nil {
				m.Close()
				return nil, nil, err
			}
		}
		return ln, m, nil
	}
}
