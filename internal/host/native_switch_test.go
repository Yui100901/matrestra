//go:build complete

package host

import (
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
	stream "github.com/Yui100901/matrestra/sdk/terminal/wss"
)

func TestWSSSwitchHTTPSFencesStaleCommands(t *testing.T) {
	n := new(nativeTest)
	h := transportFixture(t, wss.Bundle, n.start, actions.Bundle, https.Bundle)
	ctx := t.Context()
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	s := controls(t, h.roleLab)
	httpSend, err := terminal.NewHTTPS("https"+strings.TrimPrefix(n.origin, "wss"), n.roots)
	if err != nil {
		t.Fatal(err)
	}
	r := h.value("brightness", "35", 1)
	got := h.report(t, r, "current")
	op := submitAction(t, s, actor, dim(h.node))
	cmd := poll(t, h, op.ID)
	if _, err := h.client.ReportResult(ctx, success(cmd)); err != nil {
		t.Fatal(err)
	}
	queued := submitAction(t, s, actor, dim(h.node))
	prev := currentConnection(t, h, "wss")
	h.redirect(httpSend)
	if err := h.client.Renew(ctx); !errors.Is(err, terminal.Rejection{Code: device.Denied}) {
		t.Fatal("copied session", err)
	}
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	next := currentConnection(t, h, "https")
	if prev.Generation+1 != next.Generation || prev.ID != next.ID {
		t.Fatal("identity change")
	}
	if v := h.report(t, r, "current"); !v.Duplicate || v.RecordID != got.RecordID {
		t.Fatal("duplicated report")
	}
	if _, err := h.client.ReportResult(ctx, success(cmd)); !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
		t.Fatal("stale attempt", err)
	}
	if got, err := h.client.QueryAction(ctx, op.ID); err != nil || got.State != "succeeded" {
		t.Fatal(got, err)
	}
	poll(t, h, "")
	h.activate(t, "wss", false)
	if err := h.client.Renew(ctx); err != nil {
		t.Fatal("pause affected HTTPS", err)
	}
	if c, err := stream.Dial(ctx, n.origin, n.roots); err == nil {
		c.Close()
		t.Fatal("disabled stream")
	}
	h.activate(t, "wss", true)
	h.redirect(n.dial(t).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	poll(t, h, "")
	if got, err := h.client.QueryAction(ctx, queued.ID); err != nil || got.State != "blocked" {
		t.Fatal("queued before switch", got, err)
	}
}
