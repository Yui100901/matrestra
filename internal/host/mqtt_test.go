//go:build iot || rooms || mqtt || complete

package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
	"github.com/Yui100901/matrestra/sdk/terminal"
	mqttclient "github.com/Yui100901/matrestra/sdk/terminal/mqtt"

	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
)

func TestMQTTOnlyRoundtrip(t *testing.T) {
	b := new(brokerLab)
	h := transportFixture(t, mqtt.Bundle, b.start, actions.Bundle)
	d := currentConnection(t, h, "mqtt")
	r := h.value("brightness", "35", 1)
	h.report(t, r, "current")
	s := controls(t, h.roleLab)
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	o := submitAction(t, s, actor, dim(h.node))
	if o.Preview.Channel != "mqtt" {
		t.Fatal("wrong channel")
	}
	cmd := poll(t, h, o.ID)
	ctx := t.Context()
	if state, err := h.client.QueryAction(ctx, o.ID); err != nil || state.State != "sent" {
		t.Fatal("PUBACK settled an action", state, err)
	}
	if v, err := h.client.ReceiveAction(ctx, cmd.ActionRef); err != nil || v.State != "received" {
		t.Fatal(v, err)
	}
	if v, err := h.client.ReportResult(ctx, success(cmd)); err != nil || v.State != "succeeded" {
		t.Fatal(v, err)
	}
	if b.acl.commands.Load() != 1 {
		t.Fatal("command QoS/retain")
	}
	h.redirect(b.dial(t, true).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal("MQTT over WSS", err)
	}
	next := currentConnection(t, h, "mqtt")
	if next.ID != d.ID || next.Generation != d.Generation+1 {
		t.Fatal("identity")
	}
	if !h.report(t, r, "current").Duplicate {
		t.Fatal("duplicate")
	}
	poll(t, h, "")
}

func TestMQTTShutdownDuringSessionTeardown(t *testing.T) {
	b := new(brokerLab)
	b.listen(t, api.DeviceResult{Code: rand.Text() + "." + rand.Text(), Device: api.Device{ID: rand.Text()}})
	var clients []*mqttclient.Conn
	for i := range 8 {
		clients = append(clients, b.dial(t, i%2 == 0))
	}
	done := make(chan struct{}, len(clients))
	for _, c := range clients {
		go func() {
			c.Close()
			done <- struct{}{}
		}()
	}
	b.stop()
	timeout := time.After(10 * time.Second)
	for range cap(done) {
		select {
		case <-done:
		case <-timeout:
			t.Fatal("shutdown stalled while clients were disconnecting")
		}
	}
}

func TestMQTTBrokerRestartAndPause(t *testing.T) {
	b := new(brokerLab)
	h := transportFixture(t, mqtt.Bundle, b.start, actions.Bundle)
	ctx := t.Context()
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	s := controls(t, h.roleLab)
	op := submitAction(t, s, actor, dim(h.node))
	cmd := poll(t, h, op.ID)
	d := currentConnection(t, h, "mqtt")
	b.stop()
	if err := h.client.Renew(ctx); err == nil {
		t.Fatal("renewed without broker")
	}
	b.listen(t, api.DeviceResult{})
	b.wait(t)
	h.redirect(b.dial(t, false).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if next := currentConnection(t, h, "mqtt"); next.ID != d.ID || next.Generation != d.Generation+1 {
		t.Fatal("generation")
	}
	poll(t, h, "")
	if _, err := h.client.ReportResult(ctx, success(cmd)); !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
		t.Fatal("old receipt", err)
	}
	if v, err := h.client.QueryAction(ctx, op.ID); err != nil || v.State != "sent" {
		t.Fatal("unconfirmed delivery replayed", v, err)
	}
	h.activate(t, "mqtt", false)
	pause, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if err := h.client.Renew(pause); err == nil {
		t.Fatal("renewed paused")
	}
	end := time.Now().Add(5 * time.Second)
	for {
		all, err := h.device.List(h.manager)
		if err != nil || len(all) != 1 {
			t.Fatal(err)
		}
		if all[0].DetachedAt != 0 && !all[0].Online {
			break
		}
		if time.Now().After(end) {
			t.Fatal("still attached")
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.activate(t, "mqtt", true)
	b.wait(t)
	h.redirect(b.dial(t, true).Exchange)
	if err := h.client.Connect(ctx); err != nil {
		t.Fatal("resume", err)
	}
	h.advance(31 * time.Second)
	if v, err := h.client.QueryAction(ctx, op.ID); err != nil || v.State != "unknown" {
		t.Fatal(v, err)
	}
	poll(t, h, "")
}

func TestMQTTTopicsAndRetainedPolls(t *testing.T) {
	// Mochi can deliver a publication to the client before OnPublished
	// finishes. Reproduce this order without relying on sleeps.
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	b := &brokerLab{beforeSecond: gate}
	h := transportFixture(t, mqtt.Bundle, b.start, actions.Bundle)
	ctx := t.Context()
	for _, ws := range []bool{false, true} {
		test, err := mqtt5.Open(ctx, b.node(ws))
		if err != nil {
			t.Fatal(err)
		}
		r := mqtt5.Route{Key: "device." + rand.Text(), Link: test.ID(), Lane: "commands"}
		if err := test.Subscribe(ctx, r.Reply()); err == nil {
			t.Fatal("subscribed to other device")
		}
		if err := test.Publish(ctx, mqtt5.Frame{Topic: r.Request(), Payload: []byte("denied")}); err == nil {
			t.Fatal("published to other device")
		}
		test.Close()
	}
	if b.acl.rejected.Load() < 4 {
		t.Fatal("ACL not applied")
	}
	poll(t, h, "")
	b.acl.waitCommands(t, 1)
	_, actor, _ := h.operator(t, "controller", "actions.read", "actions.run")
	s := controls(t, h.roleLab)
	o := submitAction(t, s, actor, dim(h.node))
	// The trusted broker's inline publisher deliberately bypasses endpoint ACLs.
	// Deliver the exact same signed poll first under a foreign subject, a
	// different lane, with retain, and at QoS 0. None may consume the request.
	h.redirect(func(ctx context.Context, packet []byte) (device.Response, error) {
		q, _ := terminal.Outbound(ctx)
		r := mqtt5.Route{Key: b.acl.device, Link: b.first.ClientID(), Lane: "commands"}
		other := r
		other.Key = "device." + rand.Text()
		lane := r
		lane.Lane = "reports"
		for _, v := range []struct {
			topic  string
			retain bool
			qos    byte
		}{{other.Request(), false, 1}, {lane.Request(), false, 1}, {r.Request(), true, 1}, {r.Request(), false, 0}} {
			if err := b.server.Publish(v.topic, bytes.Clone(packet), v.retain, v.qos); err != nil {
				t.Fatal(err)
			}
		}
		fake := device.EncodeReply(device.Reply(h.bus.Now(), q, device.BusinessDenied))
		if err := b.server.Publish(r.Reply(), fake, true, 1); err != nil {
			t.Fatal(err)
		}
		return b.first.Exchange(ctx, packet)
	})
	cmd := poll(t, h, o.ID)
	h.redirect(b.first.Exchange)
	if got := b.acl.commands.Load(); got != 1 {
		t.Fatalf("before releasing broker callback: got %d command replies, want 1", got)
	}
	release()
	b.acl.waitCommands(t, 2)
	if v, err := h.client.ReportResult(ctx, success(cmd)); err != nil || v.State != "succeeded" {
		t.Fatal(v, err)
	}
	poll(t, h, "")
	b.acl.waitCommands(t, 3)
}
