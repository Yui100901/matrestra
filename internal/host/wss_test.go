//go:build wss || complete

package host

import (
	"context"
	"crypto/x509"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
	stream "github.com/Yui100901/matrestra/sdk/terminal/wss"
)

type nativeTest struct {
	origin string
	roots  *x509.CertPool
	first  *stream.Conn
}

func (n *nativeTest) dial(t *testing.T) *stream.Conn {
	t.Helper()
	c, err := stream.Dial(t.Context(), n.origin, n.roots)
	if err != nil {
		t.Fatal("dial", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func (n *nativeTest) start(t *testing.T, h *roleLab) (terminal.Transport, func()) {
	t.Helper()
	cfg, roots := tlsFixture(t)
	ln, handler, err := deviceGateway(t.Context(), cfg, h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	n.origin, n.roots = "wss://"+ln.Addr().String(), roots
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveListener(ctx, ln, handler, func() {}, true) }()
	stop := func() {
		if done == nil {
			return
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("stream drain")
		}
		done = nil
	}
	t.Cleanup(stop)
	n.first = n.dial(t)
	return n.first.Exchange, stop
}

func currentConnection(t *testing.T, h *sensorLab, channel string) api.Device {
	t.Helper()
	all, err := h.device.List(h.manager)
	if err != nil || len(all) != 1 || !all[0].Online || all[0].Channel != channel || all[0].DetachedAt != 0 {
		t.Fatal("connection", all, err)
	}
	return all[0]
}

func TestWSSOnlyAdmissionDeliveryAndReconnection(t *testing.T) {
	n := new(nativeTest)
	h := transportFixture(t, wss.Bundle, n.start, actions.Bundle)
	ctx := t.Context()
	if _, err := stream.Dial(ctx, n.origin, x509.NewCertPool()); err == nil {
		t.Fatal("untrusted server")
	}
	d := currentConnection(t, h, "wss")
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	s := controls(t, h.roleLab)
	r := h.value("brightness", "35", 1)
	h.report(t, r, "current")
	if _, err := h.client.ReportProperty(ctx, h.value("restricted", "1", 1)); err == nil {
		t.Fatal("protected feature")
	}
	op := submitAction(t, s, actor, dim(h.node))
	if op.Preview.Channel != "wss" {
		t.Fatal("wrong channel")
	}
	cmd := poll(t, h, op.ID)
	if got, err := h.client.ReceiveAction(ctx, cmd.ActionRef); err != nil || got.State != "received" {
		t.Fatal(got, err)
	}
	if got, err := h.client.ReportResult(ctx, success(cmd)); err != nil || got.State != "succeeded" {
		t.Fatal(got, err)
	}
	h.advance(time.Second)
	h.report(t, h.value("brightness", "60", 2), "current")
	other := n.dial(t)
	h.redirect(other.Exchange)
	if err := h.client.Renew(ctx); !errors.Is(err, terminal.Rejection{Code: device.Denied}) {
		t.Fatal("session copied to another socket", err)
	}
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	live := currentConnection(t, h, "wss")
	if live.ID != d.ID || live.Generation != d.Generation+1 {
		t.Fatal("new identity or generation")
	}
	h.redirect(n.first.Exchange)
	if err := h.client.Connect(ctx); err == nil {
		t.Fatal("stale socket reconnected")
	}
	n.first.Close()
	h.redirect(other.Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := h.client.QueryAction(ctx, op.ID); err != nil || got.Confirmation != "confirmed" {
		t.Fatal(got, err)
	}
	if _, err := h.client.ReportResult(ctx, success(cmd)); !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
		t.Fatal(err)
	}
	poll(t, h, "")
	if !h.report(t, r, "current").Duplicate {
		t.Fatal("business replay")
	}
	h.activate(t, "wss", false)
	if err := h.client.Renew(ctx); err == nil {
		t.Fatal("paused")
	}
	h.activate(t, "wss", true)
	next := n.dial(t)
	h.redirect(next.Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	other.Close()
	if err := h.client.Renew(ctx); err != nil {
		t.Fatal("late close", err)
	}
	h.stop()
	all, err := h.device.List(h.manager)
	if err != nil || len(all) != 1 || all[0].Online || all[0].DetachedAt == 0 {
		t.Fatal("still attached", all, err)
	}
	if _, err := s.Preview(actor, dim(h.node)); err == nil {
		t.Fatal("dispatch while disconnected")
	}
}
