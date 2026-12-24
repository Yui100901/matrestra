//go:build iot || rooms || sensors || complete

package host

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	scope "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestHTTPSComparison(t *testing.T) {
	h := sensorFixture(t)
	send, _, _, _ := startChannel(t, h.roleLab)
	nodes := []api.Node{h.node}
	clients := []*terminal.Client{h.client}
	for _, name := range []string{"中间", "西侧"} {
		n := addNode(t, nodeService(h.roleLab), h.manager, api.NodeType{ID: h.node.TypeID, Version: h.node.Version}, name)
		key, _ := keyPair(t)
		other, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, key, send, h.bus.Now)
		if err != nil {
			t.Fatal(err)
		}
		admission := applyDevice(t, h.device, h.manager, invite(n, 0, other.PublicKey(), false))
		if _, err := other.Enroll(t.Context(), device.Enrollment{Space: h.space, TypeID: n.TypeID, Code: admission.Code}); err != nil {
			t.Fatal(err)
		}
		if err := other.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, n)
		clients = append(clients, other)
	}
	q := api.CompareReadings{Minutes: 15}
	metadata := api.ComparisonNodes{NodeIDs: []string{nodes[0].ID, nodes[1].ID, nodes[2].ID}}
	if options, err := h.svc.ComparisonFields(h.viewer, metadata); err != nil || len(options) != 3 || len(options[0].Fields) != 2 || options[0].Fields[1].Unit != "%" {
		t.Fatal(options, err)
	}
	for _, n := range nodes {
		q.Sources = append(q.Sources, api.ObservationSource{NodeID: n.ID, Revision: n.Revision, Key: "brightness"})
	}
	compare := func(count int, delta string) api.ReadingComparison {
		t.Helper()
		result, err := h.svc.Compare(h.viewer, q)
		if err != nil || len(result.Series) != 3 || result.Count != count || result.Difference != delta || result.To != h.now.UnixMilli() {
			t.Fatalf("want %d %q got %d %q %v", count, delta, result.Count, result.Difference, err)
		}
		return result
	}
	if out := compare(0, ""); out.Series[0].Excluded != "missing" || out.Series[1].Current != nil {
		t.Fatal(out)
	}
	submit := func(i int, v device.Observation) {
		t.Helper()
		if _, err := clients[i].ReportProperty(t.Context(), v); err != nil {
			t.Fatal(i, err)
		}
	}
	submit(0, h.value("brightness", "55", 1))
	compare(1, "")
	submit(1, h.value("brightness", "63", 1))
	submit(2, h.value("brightness", "55", 1))
	if out := compare(3, "8"); out.Unit != "%" || out.Series[1].Current.ValueJSON != "63" {
		t.Fatal(out)
	}
	h.advance(time.Second)
	bad := h.value("brightness", "0", 2)
	bad.Quality = "bad"
	submit(1, bad)
	if out := compare(2, "0"); out.Series[1].Excluded != "quality" || out.Series[1].Samples[0].Quality != "bad" {
		t.Fatal("quality")
	}
	h.advance(time.Second)
	submit(1, h.value("brightness", "55", 3))
	if out := compare(3, "0"); out.Series[1].Samples[2].ValueJSON != "63" || out.Series[1].Samples[1].Reason != "quality" {
		t.Fatal("timeline")
	}
	h.advance(time.Second)
	for i := range 61 {
		v := h.value("brightness", "100", int64(4+i))
		v.Retained = true
		submit(1, v)
	}
	if line := compare(3, "0").Series[1]; len(line.Samples) != 60 || !line.More || line.Current.ValueJSON != "55" {
		t.Fatal("retained burst")
	}
	h.advance(12 * time.Second)
	if out := compare(1, ""); out.Series[0].Excluded != "stale" || out.Series[2].Excluded != "stale" {
		t.Fatal("stale")
	}
	modify := func(i int, key string) []api.ObservationSource {
		out := slices.Clone(q.Sources)
		out[i].Key = key
		return out
	}
	for _, bad := range []api.CompareReadings{
		{Sources: q.Sources[:1], Minutes: 60}, {Sources: q.Sources, Minutes: 1441},
		{Sources: append(slices.Clone(q.Sources), q.Sources[0]), Minutes: 15},
		{Sources: make([]api.ObservationSource, 9), Minutes: 60},
		{Sources: modify(2, "temperature"), Minutes: 15}, {Sources: modify(2, "restricted"), Minutes: 15},
	} {
		if data, err := h.svc.Compare(h.viewer, bad); !errors.Is(err, access.ErrInvalid) || len(data.Series) != 0 {
			t.Fatal("invalid input", err)
		}
	}
	q.Sources[0].Revision++
	if data, err := h.svc.Compare(h.viewer, q); !errors.Is(err, access.ErrConflict) || len(data.Series) != 0 {
		t.Fatal("revision", err)
	}
	q.Sources[0].Revision--
	member, reader := h.account(t, "limited")
	role := h.create(t, "观测部分", "telemetry.read", "telemetry.history")
	for _, node := range nodes[:2] {
		h.bind(t, member, role, scope.Scope(node))
	}
	if data, err := h.svc.Compare(reader, q); !errors.Is(err, access.ErrDenied) || len(data.Series) != 0 || data.Difference != "" {
		t.Fatal("partial leak", err)
	}
	binding := h.bind(t, member, role, scope.Scope(nodes[2]))
	if _, err := h.svc.Compare(reader, q); err != nil {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if options, err := h.svc.ComparisonFields(reader, metadata); !errors.Is(err, access.ErrDenied) || len(options) != 0 {
		t.Fatal("partial option leak", options, err)
	}
	if data, err := h.svc.Compare(reader, q); !errors.Is(err, access.ErrDenied) || len(data.Series) != 0 {
		t.Fatal("revoked", err)
	}
	for i, v := range []string{"0.3", "1e-1", "0.2"} {
		q.Sources[i].Key = "temperature"
		submit(i, h.value("temperature", v, 100))
	}
	compare(3, "0.2")
}
