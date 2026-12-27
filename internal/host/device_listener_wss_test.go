//go:build iot || rooms || wss || complete

package host

import (
	"context"
	"net"
	"net/http"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestWSSConsoleStopAndRestore(t *testing.T) {
	n := new(nativeTest)
	var s *devices.TLSController
	var root context.Context
	h := transportFixture(t, wss.Bundle, func(t *testing.T, h *roleLab, _ api.DeviceResult) (terminal.Transport, func()) {
		cfg, roots := tlsFixture(t)
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		cfg.DeviceListen = ln.Addr().String()
		_ = ln.Close()
		if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
			t.Fatal(err)
		}
		root = mustLogin(t, h.s, "east", "root", testSecret)
		ids, err := deviceService(t.Context(), h.runtime(), h.key)
		if err != nil {
			t.Fatal(err)
		}
		effect, err := deviceOperations(t.Context(), h.runtime(), h.key, ids)
		if err != nil {
			t.Fatal(err)
		}
		m := &deviceMux{routes: map[string]http.Handler{}}
		if err := bindWSS(t.Context(), m, ids, effect); err != nil {
			t.Fatal(err)
		}
		s, err = manageDeviceTLS(t.Context(), cfg, h.runtime(), h.key, m, brokerOptions{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Close() })
		n.origin, n.roots = "wss://"+cfg.DeviceListen, roots
		n.first = n.dial(t)
		return n.first.Exchange, func() { _ = m.Close() }
	}, actions.Bundle)
	prior := currentConnection(t, h, "wss")
	switchTo := func(action string, revision int64) {
		t.Helper()
		plan, err := s.Test(root, api.DeviceTLSChange{Action: action, Revision: revision})
		if err != nil || plan.Token == "" || plan.WSSPath == "" {
			t.Fatal("test", plan.Trial, err)
		}
		if out, err := s.Apply(root, api.DeviceTLSChange{Token: plan.Token, Revision: revision}); err != nil || out.Trial != "verified" {
			t.Fatal("apply", out.Trial, err)
		}
	}
	switchTo("disable", 0)
	if err := h.client.Renew(t.Context()); err == nil {
		t.Fatal("old stream survived listener stop")
	}
	switchTo("rollback", 1)
	h.redirect(n.dial(t).Exchange)
	if err := h.client.Connect(t.Context()); err != nil {
		t.Fatal("reconnect", err)
	}
	next := currentConnection(t, h, "wss")
	if next.ID != prior.ID || next.Generation != prior.Generation+1 {
		t.Fatal("changed identity")
	}
}
