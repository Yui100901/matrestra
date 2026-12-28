package executor

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

func run(t *testing.T, req wire.Request, reject bool) api.OpsResult {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = Invoke(bytes.NewReader(body), &out)
	var result api.OpsResult
	if reject {
		if err == nil || out.Len() != 0 {
			t.Fatal("expected rejection without output")
		}
	} else if err != nil || json.Unmarshal(out.Bytes(), &result) != nil {
		t.Fatal("missing receipt", err)
	}
	return result
}

// This directory is also an input to the production path validator. Avoid
// test driver TMPDIRs containing spaces or hidden components.
func workspace(t *testing.T) string {
	root, err := os.MkdirTemp("/tmp", "matrestra-ops-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	return root
}

func TestConfinedReadEditAndDrift(t *testing.T) {
	root := workspace(t)
	dir := filepath.Join(root, "local")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "config")
	req := wire.Request{Kind: "write", Check: true, Root: root, Path: "local/config", Content: "abc\n"}
	req.ContentDigest = digest([]byte(req.Content))
	r := run(t, req, false)
	if r.Status != "success" || r.Before != "missing" || !r.Changed || r.Output != "" {
		t.Fatal(r)
	}
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("preflight wrote a file")
	}
	req.Check, req.Expected = false, r.Before
	r = run(t, req, false)
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(req.Content)))
	if r.Status != "success" || r.After != sum || !r.Changed {
		t.Fatal(r)
	}
	st, err := os.Stat(name)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("permissions", err)
	}
	if r = run(t, req, false); r.Status != "blocked" {
		t.Fatal("accepted stale revision")
	}
	req.Expected = sum
	if r = run(t, req, false); r.Status != "success" || r.Changed || r.After != sum {
		t.Fatal("second write", r)
	}
	same, err := os.Stat(name)
	if err != nil || !os.SameFile(st, same) {
		t.Fatal("file unnecessarily replaced")
	}
	req.Content, req.Baseline = "next", strings.Repeat("a", 64)
	req.ContentDigest = digest([]byte(req.Content))
	if r = run(t, req, false); r.Status != "blocked" {
		t.Fatal("ignored baseline")
	}
	req.Baseline = sum
	if r = run(t, req, false); r.Status != "success" || r.After == sum || !r.Changed {
		t.Fatal("update", r)
	}
	req.Kind, req.Content, req.ContentDigest, req.Check = "read", "", "", true
	if r = run(t, req, false); r.Output != "" || !r.Changed || r.After != r.Before {
		t.Fatal("preflight", r)
	}
	req.Check = false
	if r = run(t, req, false); r.Output != "next" || !r.Changed {
		t.Fatal("read", r)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatal("staging file leak")
	}
}

func TestFileGuards(t *testing.T) {
	root := workspace(t)
	dir, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	req := wire.Request{Kind: "write", Root: root, Path: "safe", Content: "value", Expected: "missing"}
	req.ContentDigest = digest([]byte(req.Content))
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	run(t, req, true)
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../outside", "bad/../safe", "/tmp/absolute", "empty//item", "unavailable/file"} {
		req.Path = path
		run(t, req, true)
	}
	req.Path = "safe"
	req.Content = strings.Repeat("x", target.LogLimit+1)
	req.ContentDigest = digest([]byte(req.Content))
	run(t, req, true)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(root+"/"+name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("long", req.Content)
	write("private", "do not read")
	write("binary", "\xff")
	if err := os.Symlink(root, root+"/nested"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+"/private", root+"/link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(root+"/private", root+"/other"); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(root+"/pipe", 0600); err != nil {
		t.Fatal(err)
	}
	req.Content = ""
	req.ContentDigest = digest(nil)
	for _, path := range []string{"nested/safe", "link", "private", "other", "long", "pipe"} {
		req.Path = path
		run(t, req, true)
	}
	req.Kind, req.ContentDigest = "read", ""
	for _, path := range []string{"binary", "safe", "link", "private", "long", "pipe"} {
		req.Path = path
		run(t, req, true)
	}
	req.Root = "/"
	run(t, req, true)
}

func TestCommandPreflightAndArguments(t *testing.T) {
	marker := workspace(t) + "/marker"
	req := wire.Request{Kind: "command", Check: true, Args: []string{"/usr/bin/touch", marker}, Timeout: 1}
	if got := run(t, req, false); got.Status != "success" || got.Output != "" || got.DurationMs != 0 {
		t.Fatal(got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("preflight executed")
	}
	req.Check = false
	literal := "$(touch " + marker + "); %s"
	req.Args = []string{"/usr/bin/printf", "%s", literal}
	if got := run(t, req, false); got.Output != literal || got.Status != "success" {
		t.Fatal(got)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("arguments expanded")
	}
	req.Args = []string{"/usr/bin/printf", "\\377"}
	if got := run(t, req, false); got.Output != "[已脱敏]" {
		t.Fatal(got)
	}
	req.Args = []string{"/bin/sh", "-c", "exit 75"}
	if got := run(t, req, false); !got.Retryable || got.Status != "failed" || got.Exit != 75 {
		t.Fatal(got)
	}
	req.Args = []string{"/unavailable/matrestra-test-command"}
	if got := run(t, req, false); got.Status != "blocked" || got.Retryable {
		t.Fatal(got)
	}
	req.Timeout = 9
	run(t, req, true)
	req.Timeout = 1
	for _, args := range [][]string{nil, {"echo", "value"}, {"/bin/echo", "a\nb"}, {"/usr/../bin/echo"}} {
		req.Args = args
		run(t, req, true)
	}
	req.Kind, req.Args = "restart", []string{"/usr/bin/uname"}
	run(t, req, true)
	req.Kind = "unregistered"
	run(t, req, true)
	for _, body := range []string{strings.Repeat("x", 256<<10+1), `{"Kind":"command","Extra":true}`, `{}{}`} {
		var out bytes.Buffer
		if Invoke(strings.NewReader(body), &out) == nil || out.Len() != 0 {
			t.Fatal("invalid protocol")
		}
	}
}
