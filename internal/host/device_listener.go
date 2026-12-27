//go:build iot || rooms || wss || sensors || resources || license || complete

package host

import (
	"context"
	"crypto/tls"
	"database/sql"
	"io"
	"log"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/api"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/tlsport"
	"github.com/Yui100901/matrestra/protocol/device"
)

type deviceListener struct {
	address string
	pair    atomic.Pointer[tls.Certificate]
	cancel  context.CancelFunc
	server  *http.Server
	ln      net.Listener
	done    chan struct{}
}

func (p *deviceListener) stop() {
	if p == nil {
		return
	}
	p.cancel()
	_ = p.server.Close()
	_ = p.ln.Close()
	<-p.done
}

type deviceSwitch struct {
	mu      sync.Mutex
	closed  bool
	handler http.Handler
	current atomic.Pointer[deviceListener]
}

func (s *deviceSwitch) running() bool {
	p := s.current.Load()
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}
func (s *deviceSwitch) ready() bool {
	p := s.current.Load()
	return p != nil && s.running() && time.Now().Before(p.pair.Load().Leaf.NotAfter)
}
func (s *deviceSwitch) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.current.Swap(nil).stop()
}

// The port remains reserved across the configuration transaction. A failed
// audit or stale revision never publishes the candidate or stops the old port.
func (s *deviceSwitch) reserve(addr string, pair *tls.Certificate) (func(bool), bool) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, false
	}
	old := s.current.Load()
	if pair == nil {
		return func(commit bool) {
			defer s.mu.Unlock()
			if commit {
				s.current.Swap(nil).stop()
			}
		}, true
	}
	if old != nil && old.address == addr && s.running() {
		return func(commit bool) {
			defer s.mu.Unlock()
			if commit {
				old.pair.Store(pair)
			}
		}, true
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		s.mu.Unlock()
		return nil, false
	}
	return func(commit bool) {
		defer s.mu.Unlock()
		if !commit {
			_ = ln.Close()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		p := &deviceListener{address: addr, ln: ln, cancel: cancel, done: make(chan struct{})}
		p.pair.Store(pair)
		p.server = &http.Server{Handler: s.handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8 << 10, ErrorLog: log.New(io.Discard, "", 0), BaseContext: func(net.Listener) context.Context { return ctx }}
		tlsListener := tls.NewListener(ln, &tls.Config{
			MinVersion: tls.VersionTLS13, SessionTicketsDisabled: true,
			GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return p.pair.Load(), nil },
		})
		go func() {
			defer close(p.done)
			_ = p.server.Serve(tlsListener)
		}()
		s.current.Store(p)
		old.stop()
	}, true
}

func manageDeviceTLS(ctx context.Context, c config.Config, rt access.Runtime, master []byte, m *deviceMux, o brokerOptions) (*devices.TLSController, error) {
	root, ok := rt.Authority.(interface {
		IsInstallationRoot(context.Context, *sql.Tx, access.Subject) (bool, error)
	})
	if !ok {
		return nil, access.ErrDenied
	}
	key, err := rt.Bus.DB.Subkey(ctx, master, devices.DeviceTLSKeyPurpose)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	sw := &deviceSwitch{handler: m}
	m.stop = sw.close
	w := devices.TLSWiring{Root: root.IsInstallationRoot, Reserve: sw.reserve, Running: sw.running, HostListen: c.DeviceListen}
	if m.routes[device.HTTPSPath] != nil {
		w.HTTPSPath = device.HTTPSPath
	}
	if m.routes[device.WSSPath] != nil {
		w.WSSPath = device.WSSPath
	}
	if c.DeviceListen != "" {
		// A missing preset must not shadow an active console credential.
		w.HostPair, _ = tlsport.Certificate(c)
	}
	s, err := devices.NewDeviceTLS(ctx, rt, w, key)
	if err != nil {
		return nil, err
	}
	if o.routes != nil {
		o.routes.Get(api.Path("deviceTLSStatus"), httpx.Get(s.Status))
		o.routes.Post(api.Path("deviceTLSTest"), httpx.Post(s.Test))
		o.routes.Post(api.Path("deviceTLSApply"), httpx.Post(s.Apply))
	}
	if o.checks != nil {
		for _, id := range []string{"https", "wss"} {
			o.checks[id] = func() []api.ModuleCheck { return []api.ModuleCheck{{Code: "device_listener", Ready: sw.ready()}} }
		}
	}
	return s, nil
}
