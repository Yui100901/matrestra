package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func segmentDefinition(t *testing.T, r *opsGroup, v api.OpsExpansion, n int) api.OpsDefinition {
	t.Helper()
	d := r.definition()
	part := v.Segments[n-1]
	d.Segment = &part
	d.Nodes, d.Batches = nil, nil
	start := (n - 1) * 32
	for _, item := range v.Targets[start : start+part.Size] {
		d.Nodes = append(d.Nodes, item.Node)
	}
	for left := len(d.Nodes); left > 0; left -= 8 {
		d.Batches = append(d.Batches, min(left, 8))
	}
	return d
}

func TestOpsGroupSegmentsAndReceipts(t *testing.T) {
	r := groupedOps(t, 35)
	// An alias would otherwise straddle the segment boundary.
	freeze := r.svc.Freeze
	r.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, error) {
		target, err := freeze(ctx, tx, a, id)
		if id == r.servers[32] {
			target.Binding.Trusted.Fingerprint = "host-" + r.servers[0]
		}
		return target, err
	}
	r.exclude[r.servers[33]] = "untrusted"
	v, err := r.svc.Expand(r.actor, r.request)
	if err != nil || !v.TooMany || len(v.Segments) != 2 || v.Segments[0].Size != 32 || v.Segments[1].Size != 1 ||
		len(v.Excluded) != 3 || v.Targets[32].Node != r.servers[34] || len(v.Submitted) != 0 {
		t.Fatal("exclusions must precede segmentation", v.Segments, v.Excluded, err)
	}
	first, last := segmentDefinition(t, r, v, 1), segmentDefinition(t, r, v, 2)
	slices.Reverse(first.Nodes)
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: first}); err != nil {
		t.Fatal("ordering within a segment", err)
	}
	for _, mutate := range []func(*api.OpsDefinition){
		func(d *api.OpsDefinition) { d.Segment = nil },
		func(d *api.OpsDefinition) { d.Segment.Index = 2 },
		func(d *api.OpsDefinition) { d.SnapshotID = "" },
		func(d *api.OpsDefinition) { d.Segment.Stamp = "bad" },
		func(d *api.OpsDefinition) { d.Nodes[0] = last.Nodes[0] },
		func(d *api.OpsDefinition) { d.Nodes = d.Nodes[1:]; d.Batches[0]-- },
	} {
		bad := segmentDefinition(t, r, v, 1)
		mutate(&bad)
		if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: bad}); err == nil {
			t.Fatal("accepted forged or partial segment")
		}
	}
	ch := api.OpsChange{Action: "run", Definition: last}
	p, err := r.svc.Preview(r.actor, ch)
	if err != nil || len(p.Targets) != 1 || len(p.Excluded) != 3 {
		t.Fatal("tail preflight", err)
	}
	r.exclude[r.servers[33]] = "credential"
	if _, err := r.svc.Review(r.actor, api.OpsReview{ID: p.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("exclusion changed outside segment", err)
	}
	r.exclude[r.servers[33]] = "untrusted"
	r.fail = last.Nodes[0]
	req := r.request
	req.RoundID = applyOps(t, r.svc, r.actor, ch).RunID
	detail := r.cycle(t, req.RoundID)
	if detail.Summary.Failed != 1 || !slices.Equal(r.calls, last.Nodes) {
		t.Fatal("ran unselected hosts", detail.Summary, r.calls)
	}
	v, err = r.svc.Expand(r.actor, req)
	if err != nil || len(v.Submitted) != 1 || v.Submitted[0].Index != 2 || v.Submitted[0].Run.Failed != 1 ||
		v.Submitted[0].Run.ID != req.RoundID || v.Segments[0].RoundID != req.RoundID {
		t.Fatal("receipt must distinguish failed and unsubmitted", v.Submitted, err)
	}
	repeat := segmentDefinition(t, r, v, 2)
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: repeat}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate dispatch", err)
	}
	r.fail = ""
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "retry", Run: detail.Summary.OpsRef})
	if detail = r.cycle(t, req.RoundID); detail.Summary.Status != "success" || len(r.calls) != 2 {
		t.Fatal("existing recovery path", detail.Summary)
	}
	next := segmentDefinition(t, r, v, 1)
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "save", Definition: next}); err == nil {
		t.Fatal("continuation saved as new plan")
	}
	slices.Reverse(next.Nodes)
	change := api.OpsChange{Action: "run", Definition: next}
	stale, err := r.svc.Preview(r.actor, change)
	if err != nil {
		t.Fatal("continuation preflight", err)
	}
	second := applyOps(t, r.svc, r.actor, change).RunID
	if _, err := r.svc.Review(r.actor, api.OpsReview{ID: stale.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("parallel preview reused", err)
	}
	v, err = r.svc.Expand(r.actor, req)
	if err != nil || len(v.Submitted) != 2 || v.Submitted[0].Run.ID != second || v.Submitted[0].Run.Pending != 32 || v.Submitted[1].Run.Status != "success" {
		t.Fatal("pending vs successful", v.Submitted, err)
	}
	fresh := applyOps(t, r.svc, r.actor, ch).RunID
	if fresh == req.RoundID {
		t.Fatal("explicit new round")
	}
	other := req
	other.RoundID = "unrelated"
	if data, err := r.svc.Expand(r.actor, other); !errors.Is(err, access.ErrDenied) || len(data.Targets)+len(data.Submitted) != 0 {
		t.Fatal("invalid round leaked progress", err)
	}
	r.exclude[r.servers[33]] = "credential"
	if data, err := r.svc.Expand(r.actor, req); !errors.Is(err, access.ErrConflict) || len(data.Submitted) != 0 {
		t.Fatal("progress across changed roster", err)
	}
	r.regroup(t)
	if _, err := r.svc.Expand(r.actor, req); err == nil {
		t.Fatal("regrouped")
	}
	// Either queued run may be picked first when the clock is fixed.
	r.worker.Cycle(t.Context())
	r.worker.Cycle(t.Context())
	for _, id := range []string{second, fresh} {
		if detail, err := r.svc.Detail(r.actor, api.OpsRef{ID: id}); err != nil || detail.Summary.Status != "blocked" || len(r.calls) != 2 {
			t.Fatal("continued after membership changed", detail.Summary, err)
		}
	}
}

func TestOpsGroupSegmentScheduleAndApproval(t *testing.T) {
	r := groupedOps(t, 33)
	req := r.request
	req.Scheduled = true
	v, err := r.svc.Expand(r.actor, req)
	if err != nil || len(v.Segments) != 2 {
		t.Fatal(err)
	}
	d := segmentDefinition(t, r, v, 2)
	d.Cron, d.Zone, d.Missed = "* * * * *", "UTC", "once"
	plan := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d}).PlanID
	list, err := r.svc.List(r.actor)
	if err != nil || len(list.Plans) != 1 || list.Plans[0].Definition.ID != plan || !slices.Equal(list.Plans[0].Definition.Nodes, d.Nodes) ||
		list.Plans[0].Definition.Segment == nil || *list.Plans[0].Definition.Segment != *d.Segment {
		t.Fatal("saved segment", err)
	}
	d.Cron, d.Zone, d.Missed = "", "", ""
	req.Scheduled = false
	req.RoundID = applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	if err := r.s.Withdraw(r.admin, withdraw(r.reviewer)); err != nil {
		t.Fatal(err)
	}
	if data, err := r.svc.Expand(r.actor, req); err == nil || len(data.Submitted)+len(data.Targets) != 0 {
		t.Fatal("revoked review leaked progress", err)
	}
	if detail := r.cycle(t, req.RoundID); detail.Summary.Status != "blocked" || len(r.calls) != 0 {
		t.Fatal("dispatched after approval withdrawal", detail.Summary)
	}
}
