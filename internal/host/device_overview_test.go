//go:build iot || rooms || sensors || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	scope "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/notices"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func overviewFixture(t *testing.T) (*sensorLab, *devices.Service) {
	t.Helper()
	h := sensorFixture(t, events.Bundle, notices.Bundle)
	s, err := deviceService(t.Context(), h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	return h, s
}

func TestHTTPSDeviceOverviewFreshness(t *testing.T) {
	h, s := overviewFixture(t)
	_, reader, _ := h.operator(t, "both", "identity.read", "telemetry.read", "events.read", "events.subscribe")
	overview := func(ctx context.Context, filter string) api.DeviceOverview {
		t.Helper()
		p, err := s.Overview(ctx, api.DeviceOverviewQuery{Filter: filter})
		if err != nil || len(p.Items) != 1 || p.Matched != 1 {
			t.Fatal(filter, p, err)
		}
		return p
	}
	if p := overview(reader, "never"); p.Access.Online != 1 || p.Readings.Never != 1 || p.Readings.Stale != 0 {
		t.Fatal(p)
	}
	if p := overview(h.manager, "online"); !p.Items[0].CanReadNode || p.Readings != nil || p.Items[0].Freshness != "" || p.Inbox != nil || p.ActiveAlerts != nil {
		t.Fatal(p)
	}
	if p := overview(h.viewer, "never"); p.Items[0].CanReadNode || p.Access != nil || p.Items[0].State != "" || p.Items[0].Connection != "" {
		t.Fatal(p)
	}
	_, inventoryOnly, _ := h.operator(t, "inventoryreader", "nodes.read")
	if _, err := s.Overview(inventoryOnly, api.DeviceOverviewQuery{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("inventory link enabled a device source", err)
	}
	if _, err := s.Overview(h.admin, api.DeviceOverviewQuery{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	for _, q := range []api.DeviceOverviewQuery{{Filter: "unknown"}, {Offset: -1}} {
		if _, err := s.Overview(reader, q); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(q, err)
		}
	}
	journal := eventService(h.runtime())
	watch(t, h, journal)
	worker := eventWorker(t, h, journal)
	if _, err := journal.Follow(reader, api.Follow{NodeID: h.node.ID, NodeRevision: h.node.Revision, Field: "property.temperature", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	h.report(t, h.value("temperature", "31", 1), "current")
	h.advance(60 * time.Second)
	worker.Cycle(t.Context())
	worker.Cycle(t.Context())
	if p := overview(reader, "activeAlerts"); *p.ActiveAlerts != 1 || *p.Subscriptions != 1 || p.Readings.Fresh != 1 {
		t.Fatal(p)
	}
	if err := h.client.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := overview(reader, "waiting"); p.Access.Online != 1 || p.Readings.Waiting != 1 || p.Readings.Stale != 0 {
		t.Fatal(p)
	}
	h.report(t, h.value("brightness", "28", 1), "current")
	bad := h.value("brightness", "30", 2)
	bad.Quality = "bad"
	h.report(t, bad, "history")
	if p := overview(reader, "fresh"); p.Readings.Fresh != 1 {
		t.Fatal(p)
	}
	h.advance(15 * time.Second)
	if p := overview(reader, "stale"); p.Readings.Stale != 1 || p.Readings.Waiting != 0 {
		t.Fatal(p)
	}
	if err := h.client.Disconnect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p := overview(reader, "disconnected"); p.Access.Online != 0 || p.Access.Disconnected != 1 {
		t.Fatal(p)
	}
	h.activate(t, "events", false)
	if p := overview(reader, ""); p.ActiveAlerts != nil || p.Subscriptions != nil || p.Items[0].Subscriptions != nil {
		t.Fatal(p)
	}
}

func TestHTTPSDeviceOverviewVisibleCounts(t *testing.T) {
	h, s := overviewFixture(t)
	inv := nodeService(h.roleLab)
	ty := api.NodeType{ID: h.node.TypeID, Version: h.node.Version}
	second := addNode(t, inv, h.manager, ty, "西侧")
	hidden := addNode(t, inv, h.manager, ty, "隐蔽")
	member, viewer := h.account(t, "listener")
	role := h.create(t, "通知订阅者", "notices.read", "telemetry.events", "events.read", "events.subscribe")
	h.bind(t, member, role, scope.Scope(h.node))
	binding := h.bind(t, member, role, scope.Scope(second))
	journal := eventService(h.runtime())
	for _, n := range []api.Node{h.node, second} {
		if _, err := journal.Follow(viewer, api.Follow{NodeID: n.ID, NodeRevision: n.Revision, Field: "event.alert", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	// The newest notice is inaccessible, one other belongs to another
	// recipient, and one was already read. Only 51 span the two visible nodes.
	solo, onlyNotices, _ := h.operator(t, "inbox", "notices.read")
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for i := range 54 {
			user, id, kind, read := member.ID, h.node.ID, "event", 0
			switch i {
			case 50:
				id, kind = second.ID, "sustained"
			case 51:
				id = hidden.ID
			case 52:
				user = solo.ID
			case 53:
				read = 1
			}
			k := fmt.Sprintf("notice-%d", i)
			if _, err := tx.ExecContext(ctx, `INSERT INTO member_notices(id,space_id,member_id,node_id,event_id,field,kind,at,read_at)
 VALUES(?,?,?,?,?,'event.alert',?,?,?)`, k, h.space, user, id, k, kind, h.now.UnixMilli(), read); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Overview(onlyNotices, api.DeviceOverviewQuery{})
	if err != nil || p.Devices != 1 || p.Inbox.Records != 1 || p.Items[0].Name != "" || p.Items[0].NodeID != h.node.ID || p.Subscriptions != nil {
		t.Fatal(p, err)
	}
	box := noticeService(h.runtime())
	var before int64
	for page, want := range []int{50, 1} {
		part, err := box.List(viewer, api.NoticeQuery{All: true, Unread: true, Before: before})
		if err != nil || len(part.Items) != want {
			t.Fatal(page, len(part.Items), err)
		}
		before = part.Next
		p, err = s.Overview(viewer, api.DeviceOverviewQuery{Filter: "unread", Offset: page})
		if err != nil || p.Devices != 2 || p.Matched != 2 || len(p.Items) != 2-page || p.Inbox.Devices != 2 || p.Inbox.Records != 51 || p.Inbox.Alerts != 1 || p.Inbox.AlertDevices != 1 || *p.Subscriptions != 2 || p.Readings != nil || p.Access != nil {
			t.Fatal(page, p, err)
		}
	}
	if p, err = s.Overview(viewer, api.DeviceOverviewQuery{Filter: "alerts"}); err != nil || p.Matched != 1 || p.Items[0].NodeID != second.ID {
		t.Fatal(p, err)
	}
	if p, err = s.Overview(viewer, api.DeviceOverviewQuery{Keyword: hidden.Name}); err != nil || p.Matched != 0 || p.Next != 0 {
		t.Fatal(p, err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	p, err = s.Overview(viewer, api.DeviceOverviewQuery{})
	if err != nil || p.Devices != 1 || p.Inbox.Devices != 1 || p.Inbox.Records != 50 || p.Inbox.Alerts != 0 || len(p.Items) != 1 || p.Items[0].NodeID != h.node.ID || *p.Subscriptions != 1 {
		t.Fatal(p, err)
	}
	// Regranting the same rights does not revive a revoked subscription.
	h.bind(t, member, role, scope.Scope(second))
	if p, err = s.Overview(viewer, api.DeviceOverviewQuery{Filter: "subscriptions"}); err != nil || p.Inbox.Records != 51 || p.Matched != 1 || *p.Subscriptions != 1 {
		t.Fatal(p, err)
	}
}

func TestHTTPSDeviceOverviewIndependentScopes(t *testing.T) {
	h, s := overviewFixture(t)
	inv := nodeService(h.roleLab)
	ty := api.NodeType{ID: h.node.TypeID, Version: h.node.Version}
	second := addNode(t, inv, h.manager, ty, "二号")
	addNode(t, inv, h.manager, ty, "三号")
	member, actor := h.account(t, "partial")
	h.bind(t, member, h.create(t, "接入只读", "identity.read"), scope.Scope(second))
	p, err := s.Overview(actor, api.DeviceOverviewQuery{})
	if err != nil || p.Devices != 1 || p.Items[0].NodeID != second.ID || p.Readings != nil || p.Access.Pending != 1 || p.Access.Online != 0 {
		t.Fatal(p, err)
	}
	h.bind(t, member, h.create(t, "读数只读", "telemetry.read"), scope.Scope(h.node))
	p, err = s.Overview(actor, api.DeviceOverviewQuery{Filter: "never"})
	if err != nil || p.Devices != 2 || len(p.Items) != 1 || p.Items[0].NodeID != h.node.ID || p.Items[0].State != "" || p.Readings.Never != 1 || p.Access.Online != 0 {
		t.Fatal(p, err)
	}
	p, err = s.Overview(actor, api.DeviceOverviewQuery{Filter: "pending"})
	if err != nil || p.Matched != 1 || p.Items[0].NodeID != second.ID || p.Items[0].Freshness != "" {
		t.Fatal(p, err)
	}
}

func TestHTTPSDeviceOverviewTargets(t *testing.T) {
	h, s := overviewFixture(t)
	inventory := nodeService(h.roleLab)
	_, manager, _ := h.operator(t, "grouped", "nodes.groups", "nodes.manage", "nodes.read", "identity.read", "telemetry.read")
	_, property, _ := h.operator(t, "property", "telemetry.read")
	_, event, _ := h.operator(t, "event", "telemetry.events")
	extra := addNode(t, inventory, h.manager, api.NodeType{ID: h.node.TypeID, Version: h.node.Version}, "走廊")
	group := saveGroup(t, inventory, manager, api.NodeGroup{Name: "会议室", Members: []api.NodePlacement{{ID: h.node.ID, Revision: h.node.Revision}}})
	list := func(ctx context.Context, q api.DeviceOverviewQuery) api.DeviceOverview {
		p, err := s.Overview(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	only := api.DeviceOverviewQuery{NodeID: h.node.ID}
	if row := list(h.manager, only).Items[0]; row.LastReportedAt != nil || row.SelectionRevision != 0 || row.CanReadActions {
		t.Fatal("identity only", row)
	}
	first := list(manager, api.DeviceOverviewQuery{GroupID: group.ID, Connection: "online"})
	if first.Matched != 1 || first.Devices != 2 || len(first.Groups) != 1 || first.Groups[0].Targets != 0 || first.Items[0].NodeID != h.node.ID || *first.Items[0].LastReportedAt != 0 {
		t.Fatal("group and online", first)
	}
	if p := list(manager, api.DeviceOverviewQuery{GroupID: group.ID, NodeID: extra.ID}); p.Matched != 0 || p.Devices != 2 {
		t.Fatal("escaped group", p)
	}
	if p, err := s.Overview(property, api.DeviceOverviewQuery{GroupID: group.ID}); !errors.Is(err, access.ErrDenied) || p.Groups != nil || p.Devices != 0 {
		t.Fatal("hidden group", p, err)
	}
	if _, err := s.Overview(manager, api.DeviceOverviewQuery{Connection: "broken"}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid state", err)
	}
	h.report(t, h.value("brightness", "40", 1), "current")
	received := h.bus.Now().UnixMilli()
	h.advance(time.Second)
	if _, err := h.client.ReportEvent(t.Context(), h.value("alert", `{"hot":true}`, 2)); err != nil {
		t.Fatal(err)
	}
	eventAt := h.bus.Now().UnixMilli()
	h.advance(time.Second)
	bad := h.value("brightness", "20", 3)
	bad.Retained = true
	h.report(t, bad, "history")
	for _, tc := range []struct {
		ctx  context.Context
		want int64
	}{{property, received}, {event, eventAt}, {h.viewer, eventAt}} {
		row := list(tc.ctx, only).Items[0]
		if row.LastReportedAt == nil || *row.LastReportedAt != tc.want || row.State != "" || row.Connection != "" || row.SelectionRevision != 0 {
			t.Fatal("last report scope", row, tc.want)
		}
	}
	h.advance(15 * time.Second)
	if p := list(manager, api.DeviceOverviewQuery{Filter: "abnormal", GroupID: group.ID}); p.Matched != 1 || *p.Abnormal != 1 || p.Items[0].NodeID != h.node.ID {
		t.Fatal("stale", p)
	}
	if err := h.client.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	if row := list(h.viewer, only).Items[0]; row.Freshness != "waiting" || *row.LastReportedAt != 0 {
		t.Fatal("old session reused", row)
	}
}
