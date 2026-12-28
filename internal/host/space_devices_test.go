package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	logcontract "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/services"
	service "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
)

func TestSpaceLifecycleDeviceReceiptOnly(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "隔离设备"})
	if err != nil {
		t.Fatal(err)
	}
	a := mustLogin(t, h.s, "west", "root", testSecret)
	inv := nodeService(h)
	n := addNode(t, inv, a, nodeType(t, inv, a, "测试设备"), "西区")
	sim := makeDeviceLab(t, h, a, n)
	key, pub := keyPair(t)
	change := invite(n, 0, pub, false)
	ticket, err := sim.device.Review(a, api.DeviceReview{Change: change, Proof: api.Proof{Password: testSecret}})
	if err != nil {
		t.Fatal(err)
	}
	v, err := sim.device.Apply(a, api.ApplyDevice{Change: change, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	c := simulatedDevice{sim, key, v}
	c.enroll(t)
	session := c.connect(t)
	status := h.moveSpace(t, west.ID, "pause")
	if status.Work.Devices != 1 || status.CanArchive {
		t.Fatal(status)
	}
	c.send(t, c.use(session, "renew"), device.Unavailable)
	c.send(t, c.request("probe"), device.Unavailable)
	pull := c.use(session, "action")
	pull.Body, _ = json.Marshal(device.ActionRequest{Mode: "pull"})
	c.send(t, pull, device.Unavailable)
	sim.now = sim.now.Add(time.Second)
	receipt := c.use(session, "action")
	receipt.Body, _ = json.Marshal(device.ActionRequest{Mode: "received", Received: &device.ActionRef{OperationID: rand.Text(), Target: n.ID, Attempt: rand.Text(), Generation: session.Generation}})
	calls := 0
	packet := c.sign(t, receipt)
	reply, err := sim.device.Exchange(t.Context(), packet, func(_ context.Context, _ *sql.Tx, sub contract.Subject, req device.Request) (json.RawMessage, device.Code, error) {
		if sub.Space != west.ID || sub.DeviceID != v.Device.ID || sub.Generation != session.Generation || req.ID != receipt.ID {
			t.Fatal(sub)
		}
		calls++
		return json.RawMessage("{}"), device.OK, nil
	})
	if err != nil || reply.Code != device.OK || calls != 1 || reply.IdleUntil != session.IdleUntil {
		t.Fatal(reply, err, calls)
	}
	c.send(t, receipt, device.Replayed)
	c.send(t, c.use(session, "disconnect"), device.OK)
	if got := h.spaceStatus(t, west.ID); got.Work.Devices != 0 || !got.CanArchive {
		t.Fatal(got)
	}
	h.moveSpace(t, west.ID, "archive")
	h.moveSpace(t, west.ID, "resume")
	c.send(t, c.use(session, "renew"), device.Denied)
	if next := c.connect(t); next.Generation <= session.Generation {
		t.Fatal("old generation revived")
	}
}

func TestSpaceLifecycleDropsOnlyTargetLogReaders(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, logs.Bundle)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "隔离日志"})
	if err != nil {
		t.Fatal(err)
	}
	a, b := mustLogin(t, h.s, "west", "root", testSecret), mustLogin(t, h.s, "east", "root", testSecret)
	s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"service": stream.Stored(h.runtime(), "services",
		func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
			return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
		},
		func(_ context.Context, _ *sql.Tx, _ string, _ string, c logcontract.Cursor) (logcontract.Batch, error) {
			c.Offset++
			return logcontract.Batch{Next: c, Lines: []logcontract.Entry{{Text: "ok"}}}, nil
		})}}
	h.s.RegisterSpaceHooks(s.SpaceHooks())
	open := func(ctx context.Context) (api.LogRequest, api.LogCursor) {
		v := api.LogSource{Name: "watch", Kind: "service", Target: "example", Enabled: true}
		review, err := s.Review(ctx, api.LogReview{Source: v})
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.Apply(ctx, api.LogApply{Source: v, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		req := api.LogRequest{LogRef: v.LogRef, Position: "start"}
		cursor, err := s.Open(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return req, cursor
	}
	req, first := open(a)
	_, second := open(b)
	if v := h.spaceStatus(t, west.ID); v.Work.Subscriptions != 1 {
		t.Fatal(v)
	}
	paused := h.moveSpace(t, west.ID, "pause")
	if paused.Work.Subscriptions != 0 || !paused.CanArchive {
		t.Fatal(paused)
	}
	if _, err := s.Open(a, req); !errors.Is(err, work.ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := s.Poll(b, second); err != nil {
		t.Fatal(err)
	}
	h.moveSpace(t, west.ID, "resume")
	if _, err := s.Poll(a, first); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revived old cursor", err)
	}
	if _, err := s.Open(a, req); err != nil {
		t.Fatal(err)
	}
}
