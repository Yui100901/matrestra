package executor

import (
	"os"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
)

func TestFileSyntaxDigestAndPreflightBaseline(t *testing.T) {
	root := workspace(t)
	path := root + "/settings"
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	req := wire.Request{Kind: "write", Root: root, Path: "settings", Check: true, Expected: digest([]byte("old")), Validation: "JSON", Content: "{}"}
	for _, check := range []bool{true, false} {
		req.Check = check
		run(t, req, true) // missing digest
		forged := req
		forged.ContentDigest = digest([]byte("different"))
		run(t, forged, true)
		for _, pair := range [][2]string{{"JSON", "{"}, {"INI", "a=1\na=2"}, {"unknown", "ok"}} {
			bad := req
			bad.Validation, bad.Content = pair[0], pair[1]
			bad.ContentDigest = digest([]byte(bad.Content))
			run(t, bad, true)
		}
		for _, baseline := range []bool{false, true} {
			stale := req
			stale.ContentDigest = digest([]byte(req.Content))
			if baseline {
				stale.Baseline = digest([]byte("older"))
			} else {
				stale.Expected = "missing"
			}
			if v := run(t, stale, false); v.Status != "blocked" || v.Before != req.Expected || v.Backup {
				t.Fatal(v)
			}
		}
	}
	req.ContentDigest = digest([]byte(req.Content))
	req.Check = true
	if v := run(t, req, false); v.Status != "success" || v.Before != req.Expected || v.After != v.Before || !v.Changed {
		t.Fatal(v)
	}
	if body, err := os.ReadFile(path); err != nil || string(body) != "old" {
		t.Fatal("preflight or rejected request wrote a file")
	}
	req.Check = false
	if v := run(t, req, false); v.Status != "success" || v.After != req.ContentDigest || !v.Changed {
		t.Fatal(v)
	}
	req.Kind = "read"
	run(t, req, true)
}
