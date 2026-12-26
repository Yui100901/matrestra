//go:build iot || rooms || complete

package host

import (
	"database/sql"
	"testing"

	"github.com/Yui100901/matrestra/api"
	nodecontract "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
)

func TestBatchHistoryPagesOnlyReadableTargets(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	m, limited, _ := b.operator(t, "local-viewer", "nodes.read", "batches.read")
	first := b.group.Members[0]
	b.bind(t, m, b.create(t, "only-one", "actions.read"), nodecontract.Scope(api.Node{ID: first.ID, Kind: b.def.Kind}))
	full, request := b.group, b.request
	b.group = saveGroup(t, nodeService(b.roleLab), b.actor, api.NodeGroup{Name: "单灯", Members: []api.NodePlacement{first}})
	b.freeze(t)
	finish := func() api.Batch {
		t.Helper()
		start := b.apply(t, b.preview(t))
		for _, row := range start.Items {
			b.result(t, b.pull(t, row, true), "succeeded")
		}
		done := b.get(t, start.Summary.ID)
		if done.Summary.State != "finished" {
			t.Fatal(done.Summary.State)
		}
		return done
	}
	own := finish()
	if own.Summary.FrozenAt <= 0 || own.Summary.ApprovedAt < own.Summary.FrozenAt {
		t.Fatal("missing recorded approval", own.Summary)
	}
	meter := &overviewConnector{driver: b.db.Read().Driver()}
	if err := b.db.Read().QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&meter.path); err != nil {
		t.Fatal(err)
	}
	reader := sql.OpenDB(meter)
	defer reader.Close()
	measured := *b.svc
	measured.Authority = measuredOverview{b.svc.Authority, reader}
	misses := func() int {
		meter.queries = 0
		page, err := measured.List(b.reader, api.BatchQuery{Keyword: "未命中的组名"})
		if err != nil || len(page.Items) != 0 || page.Next != 0 {
			t.Fatal("unexpected match", err)
		}
		return meter.queries
	}
	small := misses()
	b.group, b.request = full, request
	for range 21 {
		finish()
	}
	large := misses()
	t.Logf("search 1 vs 22 batches: %d vs %d queries", small, large)
	if small < 2 || large != small {
		t.Fatal("per-batch query on search", small, large)
	}
	restricted, err := b.svc.List(limited, api.BatchQuery{})
	if err != nil || len(restricted.Items) != 1 || restricted.Next != 0 || restricted.Items[0].ID != own.Summary.ID {
		t.Fatalf("expected only earlier visible run. rows=%d next=%d err=%v", len(restricted.Items), restricted.Next, err)
	}
	empty, err := b.svc.List(limited, api.BatchQuery{GroupID: full.ID})
	if err != nil || len(empty.Items) != 0 || empty.Next != 0 {
		t.Fatal("hidden cursor", empty.Next, err)
	}
	matches, err := b.svc.List(b.reader, api.BatchQuery{State: "finished", Keyword: " 单灯 "})
	if err != nil || len(matches.Items) != 1 || matches.Items[0].ID != own.Summary.ID || matches.Next != 0 {
		t.Fatal("filter", matches, err)
	}
	if _, err := b.svc.List(b.reader, api.BatchQuery{State: "absent"}); err == nil {
		t.Fatal("invalid filter")
	}
	top, err := b.svc.List(b.reader, api.BatchQuery{})
	if err != nil || len(top.Items) != 20 || top.Next != top.Items[19].Cursor {
		t.Fatal("first page", len(top.Items), top.Next, err)
	}
	tail, err := b.svc.List(b.reader, api.BatchQuery{Before: top.Next})
	if err != nil || len(tail.Items) != 2 || tail.Next != 0 || tail.Items[1].ID != own.Summary.ID {
		t.Fatal("history tail", len(tail.Items), tail.Next, err)
	}
}
