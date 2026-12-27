package domain

import (
	"math"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestCapacityEstimates(t *testing.T) {
	n := func(x int64) *int64 { return &x }
	proposal := api.DeliveryEstimate{ArchiveBytes: n(1<<24 + 1), SourceFiles: n(4097),
		Products: []api.OutputEstimate{{Bytes: n(8 << 20), Entries: n(2048)}, {Bytes: n(8<<20 + 1), Entries: n(2049)}, {Bytes: n(65 << 20)}, {Bytes: n(0)}}}
	report, ok := Assess(proposal, false)
	if !ok || report.Source != "manual" || report.Blocked || report.ProductCount != 4 || len(report.Checks) != 7 {
		t.Fatal(report)
	}
	for i, want := range []*int64{n(1<<24 + 1), n(4097), n(2048), n(2049), nil, nil, n(81<<20 + 1)} {
		c := report.Checks[i]
		if c.Limit != 0 || c.Blocked || c.AtLeast || (c.Used == nil) != (want == nil) || want != nil && *c.Used != *want {
			t.Fatal(i, c)
		}
	}
	secret, ok := Assess(proposal, true)
	if !ok || !secret.Blocked || len(secret.Checks) != 8 {
		t.Fatal(secret)
	}
	for _, c := range secret.Checks {
		if c.Blocked != (c.Code == "build_credential") {
			t.Fatal(c)
		}
	}
	empty, ok := Assess(api.DeliveryEstimate{}, true)
	if !ok || empty.Blocked || empty.Checks[2].Used != nil || empty.ProductCount != 0 {
		t.Fatal(empty)
	}
	for _, v := range []int64{0, 1 << 24, 1<<24 + 1, 1 << 52, math.MaxInt64} {
		result, ok := Assess(api.DeliveryEstimate{Products: []api.OutputEstimate{{Bytes: n(v)}, {}}}, false)
		last := result.Checks[len(result.Checks)-1]
		if !ok || !last.AtLeast || last.Used == nil || *last.Used != v || result.Blocked {
			t.Fatal("partial", v, result)
		}
	}
	for _, e := range []api.DeliveryEstimate{
		{SourceFiles: n(-1)}, {ArchiveBytesExact: "-1"}, {SourceFilesExact: "1e9"},
		{SourceFiles: n(1), SourceFilesExact: "1"},
		{Products: []api.OutputEstimate{{Bytes: n(-1)}}}, {Products: []api.OutputEstimate{{Entries: n(-1)}}},
		{Products: []api.OutputEstimate{{BytesExact: "00"}}}, {Products: []api.OutputEstimate{{EntriesExact: "1.0"}}},
	} {
		if _, ok := Assess(e, false); ok {
			t.Fatal("invalid estimate accepted", e)
		}
	}
}

func TestCapacityBeyondJSONPrecision(t *testing.T) {
	const exact = "9223372036854775807"
	v := int64(math.MaxInt64)
	input := api.DeliveryEstimate{ArchiveBytes: &v, SourceFilesExact: "9007199254740993",
		Products: []api.OutputEstimate{{Bytes: &v, Entries: &v}, {BytesExact: exact}, {BytesExact: "18446744073709551616"}}}
	copy := StoredEstimate(&input)
	if copy.ArchiveBytes != nil || copy.ArchiveBytesExact != exact || copy.Products[0].BytesExact != exact || input.Products[0].Bytes == nil || input.Products[0].BytesExact != "" {
		t.Fatal("changed original or rounded", copy)
	}
	for _, e := range []*api.DeliveryEstimate{&input, copy} {
		r, ok := Assess(*e, false)
		if !ok || r.Blocked || r.Checks[0].Exact != exact || r.Checks[1].Exact != input.SourceFilesExact || r.Checks[2].Exact != exact {
			t.Fatal(r)
		}
		total := r.Checks[len(r.Checks)-1]
		if total.Used != nil || total.AtLeast || total.Exact != "36893488147419103230" {
			t.Fatal(total)
		}
	}
}
