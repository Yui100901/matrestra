//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	control "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

func routeAction(t *testing.T, h *sensorLab, host string, port int) string {
	t.Helper()
	inv := nodeService(h.roleLab)
	current, err := inv.Detail(h.manager, api.NodeRef{ID: h.node.ID})
	if err != nil {
		t.Fatal(err)
	}
	e := &current.Endpoints[0]
	e.Host, e.Port = host, port
	c := api.NodeChange{ID: h.node.ID, Name: h.node.Name, TypeID: h.node.TypeID, Version: h.node.Version, Revision: h.node.Revision, Action: "update", Endpoints: current.Endpoints}
	ticket, err := inv.Review(h.manager, api.NodeReview{Change: c})
	if err != nil {
		t.Fatal(err)
	}
	h.node, err = inv.Save(h.manager, api.SaveNode{Change: c, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	return e.ID
}
func actionWorker(t *testing.T, h *sensorLab, s *control.Service) *work.Worker {
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(e error) { t.Fatal(e) }
	return w
}
func TestHTTPSActionsPinnedGateway(t *testing.T) {
	serverCfg, _ := tlsFixture(t)
	clientCfg, pool := tlsFixtureFor(t, x509.ExtKeyUsageClientAuth)
	cert, err := tls.LoadX509KeyPair(serverCfg.DeviceCert, serverCfg.DeviceKey)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	delivered := make(chan device.Command, 3)
	gateway := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var v device.Command
		raw, err := io.ReadAll(io.LimitReader(r.Body, device.DataLimit+1))
		if err != nil || r.Method != "POST" || r.URL.Path != "/device/v1/action" || r.TLS.Version != tls.VersionTLS13 || len(r.TLS.VerifiedChains) == 0 ||
			device.Decode(raw, &v) != nil || !v.Valid() {
			t.Error("invalid gateway request")
			w.WriteHeader(400)
			return
		}
		delivered <- v
		if calls.Load() == 2 {
			// Lose the gateway response only after the peer has the command.
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	gateway.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	gateway.StartTLS()
	defer gateway.Close()
	addr := gateway.Listener.Addr().(*net.TCPAddr)
	t.Setenv("MATRESTRA_GATEWAYS", addr.String())
	t.Setenv("MATRESTRA_GATEWAY_CA", serverCfg.DeviceCert)
	t.Setenv("MATRESTRA_GATEWAY_CERT", clientCfg.DeviceCert)
	t.Setenv("MATRESTRA_GATEWAY_KEY", clientCfg.DeviceKey)
	h := sensorFixture(t, actions.Bundle)
	route := routeAction(t, h, addr.IP.String(), addr.Port)
	_, ctx, _ := h.operator(t, "sender", "actions.read", "actions.run", "actions.high")
	s := controls(t, h.roleLab)
	in := dim(h.node)
	in.EndpointID = route
	if _, err := s.Preview(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("endpoint has no dim capability", err)
	}
	in.Action, in.InputsJSON, in.TimeoutSeconds = "reset", "{}", 300
	o := submitAction(t, s, ctx, in)
	poll(t, h, "")
	w := actionWorker(t, h, s)
	w.Cycle(t.Context())
	var cmd device.Command
	select {
	case cmd = <-delivered:
	default:
		t.Fatal("missing gateway request")
	}
	if cmd.OperationID != o.ID || cmd.Target != h.node.ID || cmd.Action != "reset" {
		t.Fatal(cmd)
	}
	if v, err := s.Get(ctx, api.ActionRef{ID: o.ID}); err != nil || v.State != "received" || v.FinishedAt != 0 {
		t.Fatal("HTTP 202 is not execution", v, err)
	}
	if v, err := h.client.ReportResult(t.Context(), success(&cmd)); err != nil || v.State != "succeeded" {
		t.Fatal(v, err)
	}
	preview, err := s.Preview(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	another := submitAction(t, s, ctx, in)
	routeAction(t, h, "127.0.0.2", addr.Port)
	if _, err := s.Apply(ctx, api.ApplyAction{PreviewID: preview.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale endpoint", err)
	}
	w.Cycle(t.Context())
	if v, err := s.Get(ctx, api.ActionRef{ID: another.ID}); err != nil || v.State != "blocked" || v.Attempts != 0 {
		t.Fatal(v, err)
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}

	in.EndpointID = routeAction(t, h, addr.IP.String(), addr.Port)
	in.NodeRevision, in.TimeoutSeconds = h.node.Revision, 30
	// The fixture clock is frozen during setup, but the TLS client uses a
	// real socket deadline. Start this short window at the actual issue time.
	h.advance(max(0, time.Since(h.bus.Now())))
	lost := submitAction(t, s, ctx, in)
	w.Cycle(t.Context())
	select {
	case cmd = <-delivered:
	default:
		t.Fatal("gateway did not read command")
	}
	ref := api.ActionRef{ID: lost.ID}
	if v, err := s.Get(ctx, ref); err != nil || v.State != "sent" || v.Reason != "transport" || cmd.OperationID != lost.ID {
		t.Fatal("missing response", v, err)
	}
	h.advance(31 * time.Second)
	for range 3 {
		w.Cycle(t.Context())
	}
	poll(t, h, "")
	unknown, err := s.Get(ctx, ref)
	if err != nil || unknown.State != "unknown" || unknown.Attempts != 1 || calls.Load() != 2 {
		t.Fatal("replayed after gateway disconnect", unknown, err, calls.Load())
	}
	h.advance(time.Second)
	if _, err = h.client.ReportResult(t.Context(), success(&cmd)); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get(ctx, ref); err != nil || v.State != "unknown" || v.LateOutcome != "succeeded" || v.LateAt <= v.FinishedAt || v.FinishedAt != unknown.FinishedAt {
		t.Fatal("late receipt changed gateway history", v, err)
	}
	t.Log("mTLS gateway dropped after delivery, one attempt, unknown, late success separate")
}

type controlledGateway struct {
	opens, sends int
	never        bool
}

func (g *controlledGateway) Allowed(api.NodeEndpoint) bool { return true }
func (g *controlledGateway) Open(context.Context, api.NodeEndpoint) (control.Connection, error) {
	g.opens++
	if g.opens < 3 || g.never {
		return nil, errors.New("connection unavailable")
	}
	return g, nil
}
func (g *controlledGateway) Send(context.Context, device.Command) bool { g.sends++; return false }
func (g *controlledGateway) Close() error                              { return nil }

func TestHTTPSActionsRetryOnlyBeforeSend(t *testing.T) {
	h := sensorFixture(t, actions.Bundle)
	e, err := nodeService(h.roleLab).Detail(h.manager, api.NodeRef{ID: h.node.ID})
	if err != nil {
		t.Fatal(err)
	}
	_, ctx, _ := h.operator(t, "switcher", "actions.read", "actions.run", "actions.high")
	s := controls(t, h.roleLab)
	in := dim(h.node)
	in.Action, in.InputsJSON, in.EndpointID = "reset", "{}", e.Endpoints[0].ID
	// The shared inventory fixture names a DNS host. Even an injected
	// transport cannot grant an address the gateway registry would reject.
	s.Gateway = &controlledGateway{}
	if _, err = s.Preview(ctx, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted a DNS destination", err)
	}
	in.EndpointID = routeAction(t, h, "127.0.0.1", 443)
	in.NodeRevision = h.node.Revision
	w := actionWorker(t, h, s)
	for _, never := range []bool{true, false} {
		g := &controlledGateway{never: never}
		s.Gateway = g
		op := submitAction(t, s, ctx, in)
		for range 4 {
			w.Cycle(t.Context())
			h.advance(3 * time.Second)
		}
		v, err := s.Get(ctx, api.ActionRef{ID: op.ID})
		if err != nil || v.Attempts != 3 || g.opens != 3 {
			t.Fatal(v, err, g.opens)
		}
		if never {
			if v.State != "blocked" || v.Reason != "unsent" || g.sends != 0 {
				t.Fatal(v, g.sends)
			}
		} else {
			if v.State != "sent" || g.sends != 1 {
				t.Fatal(v, g.sends)
			}
			h.advance(31 * time.Second)
			w.Cycle(t.Context())
			w.Cycle(t.Context())
			v, err = s.Get(ctx, api.ActionRef{ID: op.ID})
			if err != nil || v.State != "unknown" || g.sends != 1 {
				t.Fatal(v, g.sends, err)
			}
		}
	}
}
