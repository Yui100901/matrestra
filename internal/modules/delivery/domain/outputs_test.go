package domain

import (
	"fmt"
	"github.com/Yui100901/matrestra/api"
	"slices"
	"testing"
)

func TestProductSet(t *testing.T) {
	var p []api.BuildProduct
	for i := 0; i < 128; i++ {
		p = append(p, api.BuildProduct{Name: fmt.Sprintf("v%d", i), Kind: "directory", Path: fmt.Sprintf("out/path%d", i)})
	}
	if !Products(nil) || !Products(p[:1]) || !Products(p) {
		t.Fatal("size-dependent product validation")
	}
	for _, bad := range []api.BuildProduct{
		{Name: "v0", Kind: "file", Path: "extra"},
		{Name: "v56", Kind: "file", Path: "extra"},
		{Name: "more", Kind: "file", Path: "OUT/path57"},
		{Name: "more", Kind: "file", Path: "out/path70/sub"},
		{Name: "more", Kind: "directory", Path: "out"},
	} {
		got := append(slices.Clone(p), bad)
		if Products(got) {
			t.Fatal("accepted conflict", bad)
		}
		slices.Reverse(got)
		if Products(got) {
			t.Fatal("order-specific conflict", bad)
		}
	}
}

func TestProductNamesStayBound(t *testing.T) {
	p := api.BuildProfile{Products: []api.BuildProduct{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	aliases := OutputAliases(p)
	if aliases.Artifact != "a" || aliases.Secondary != "b" {
		t.Fatal(aliases)
	}
	p.Aliases = &aliases
	p.Products = []api.BuildProduct{{Name: "c"}, {Name: "b"}, {Name: "d"}}
	if got := OutputPorts(p); got["artifact"] != "" || got["secondary"] != "b" || got[api.ProductPort("c")] != "c" {
		t.Fatal(got)
	}
}
