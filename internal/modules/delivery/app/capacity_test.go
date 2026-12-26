package app

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
)

func TestAtomicProductCapacity(t *testing.T) {
	b := build{Definition: api.BuildProfile{Products: []api.BuildProduct{
		{Name: "one", Path: "one", Kind: "file"}, {Name: "two", Path: "two", Kind: "file"},
	}}}
	payload := make([]byte, 8<<20+1)
	file := func(n int) domain.Content {
		data := payload[:n]
		return domain.Content{Files: []domain.File{{Data: data}}, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	}
	reply := runner.Reply{Status: "success", Platform: "linux/amd64", Output: "value", Products: []domain.Content{file(8 << 20), file(8 << 20)}}
	r := api.BuildResult{}
	if got := receiveBuild(b, &r, reply); len(got) != 2 || r.Status != "success" || r.Output != "value" || got[0].Meta.Bytes+got[1].Meta.Bytes != 16777216 {
		t.Fatal("two 8 MiB outputs", r, len(got))
	}
	for i := range reply.Products {
		prior := reply.Products[i]
		reply.Products[i] = file(8<<20 + 1)
		r = api.BuildResult{}
		got := receiveBuild(b, &r, reply)
		if got != nil || r.Status != "failed" || r.Output != "" || BuildOutputs(r) != nil || r.Capacity == nil ||
			r.Capacity.Code != "product_bytes" || *r.Capacity.Used != 16777217 || r.Capacity.Limit != 16777216 || r.Capacity.AtLeast {
			t.Fatal("no partial registration", i, r)
		}
		reply.Products[i] = prior
	}
	reply.Products[1].Digest = "changed"
	r = api.BuildResult{}
	if got := receiveBuild(b, &r, reply); got != nil || r.Status != "failed" || r.Capacity != nil {
		t.Fatal("digest mismatch is not a capacity error", r)
	}

	// Every empty child directory is an entry. The product root is not.
	b.Definition.Products[1].Kind = "directory"
	digest := sha256.New()
	digest.Write([]byte("tree-v1\x00"))
	dirs := make([]domain.File, 2048)
	for i := range dirs {
		dirs[i] = domain.File{Path: fmt.Sprintf("d%04d", i), Directory: true}
		fmt.Fprintf(digest, "D\x00%s\x00", dirs[i].Path)
	}
	reply.Products[1] = domain.Content{Files: dirs, Digest: fmt.Sprintf("%x", digest.Sum(nil))}
	r = api.BuildResult{}
	if got := receiveBuild(b, &r, reply); len(got) != 2 || got[1].Meta.Entries != 2048 {
		t.Fatal("per-product count", r)
	}
	reply.Products[1].Files = append(dirs, domain.File{Path: "extra", Directory: true})
	r = api.BuildResult{}
	if got := receiveBuild(b, &r, reply); got != nil || r.Status != "failed" || r.Capacity == nil ||
		r.Capacity.Code != "product_entries" || r.Capacity.Product != 2 || *r.Capacity.Used != 2049 || r.Capacity.Limit != 2048 {
		t.Fatal("entry overflow", r)
	}
}

func TestSenderCapacityHints(t *testing.T) {
	b := build{Definition: api.BuildProfile{Products: []api.BuildProduct{{Kind: "directory"}}}}
	for _, tc := range []struct {
		c    runner.Overflow
		want bool
	}{
		{runner.Overflow{Code: "product_bytes", Used: 16777217, Product: 1}, true},
		{runner.Overflow{Code: "product_entries", Used: 2049, Product: 1}, true},
		{runner.Overflow{Code: "product_entries", Used: 2048, Product: 1}, false},
		{runner.Overflow{Code: "product_entries", Used: 2049, Product: 2}, false},
		{runner.Overflow{Code: "private-path", Used: 2049, Product: 1}, false},
	} {
		r := api.BuildResult{}
		reply := runner.Reply{Status: "failed", Output: "private", Capacity: &tc.c}
		if got := receiveBuild(b, &r, reply); got != nil || r.Status != "failed" || (r.Capacity != nil) != tc.want || r.Capacity != nil && !r.Capacity.AtLeast || r.Output != "" {
			t.Fatal(tc, r)
		}
	}
	r := api.BuildResult{}
	b.Credential = "job-secret"
	b.Definition.Products = nil
	reply := runner.Reply{Status: "failed", Log: "private", Output: "private", Capacity: &runner.Overflow{Code: "product_bytes", Used: 16777217, Product: 1}}
	if got := receiveBuild(b, &r, reply); got != nil || r.Output != "" || r.Log != "" || r.Capacity != nil {
		t.Fatal("private step exposed a hint", r)
	}
}
