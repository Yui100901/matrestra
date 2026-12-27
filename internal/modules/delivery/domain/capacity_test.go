package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestCapacityEstimates(t *testing.T) {
	n := func(x int64) *int64 { return &x }
	proposal := api.DeliveryEstimate{ArchiveBytes: n(1 << 24), SourceFiles: n(4096),
		Products: []api.OutputEstimate{{Bytes: n(8 << 20), Entries: n(2048)}, {Bytes: n(8 << 20), Entries: n(2048)}}}
	report, ok := Assess(proposal, false)
	if !ok || report.Blocked || len(report.Checks) != 5 {
		t.Fatalf("inclusive limits: %+v", report)
	}
	for _, c := range report.Checks {
		if c.Used == nil || *c.Used != c.Limit || c.AtLeast || c.Blocked {
			t.Fatal("inclusive", c)
		}
	}
	*proposal.ArchiveBytes++
	*proposal.SourceFiles++
	*proposal.Products[1].Bytes++
	*proposal.Products[1].Entries++
	report, ok = Assess(proposal, true)
	if !ok || !report.Blocked || len(report.Checks) != 6 {
		t.Fatal("multiple blockers", report)
	}
	for i, code := range []string{"source_bytes", "source_files", "product_entries", "product_entries", "product_bytes", "build_credential"} {
		c := report.Checks[i]
		if c.Code != code || c.Blocked != (i != 2) || c.Used == nil || c.Blocked != (*c.Used > c.Limit) || i == 3 && c.Product != 2 {
			t.Fatal("blocker", c)
		}
	}
	empty, ok := Assess(api.DeliveryEstimate{}, true)
	if !ok || empty.Blocked || empty.Checks[2].Used != nil {
		t.Fatal("unknown output treated as zero or blocked", empty)
	}
	for _, v := range []int64{0, MaxProductBytes, MaxProductBytes + 1} {
		result, ok := Assess(api.DeliveryEstimate{Products: []api.OutputEstimate{{Bytes: n(v)}, {}}}, false)
		last := result.Checks[len(result.Checks)-1]
		if !ok || !last.AtLeast || last.Used == nil || *last.Used != v || result.Blocked != (v > MaxProductBytes) {
			t.Fatal("partial", v, result)
		}
	}
	products := []api.OutputEstimate{{Bytes: n(1)}, {Bytes: n(2)}, {Bytes: n(3)}, {Bytes: n(4)}}
	all, ok := Assess(api.DeliveryEstimate{Products: products}, false)
	if !ok || *all.Checks[len(all.Checks)-1].Used != 10 {
		t.Fatal("missing estimate", all)
	}
	for _, e := range []api.DeliveryEstimate{
		{SourceFiles: n(-1)}, {ArchiveBytes: n(MaxEstimate + 1)},
		{Products: []api.OutputEstimate{{Bytes: n(-1)}}}, {Products: []api.OutputEstimate{{Entries: n(-1)}}},
	} {
		if _, ok := Assess(e, false); ok {
			t.Fatal("invalid estimate accepted", e)
		}
	}
}
