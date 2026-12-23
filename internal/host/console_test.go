package host

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsoleAssetsAndDeepLinks(t *testing.T) {
	r := router(func() bool { return true })
	dir := t.TempDir()
	if _, err := mountConsole(r, dir); err == nil {
		t.Fatal("accepted missing entry")
	}
	if err := os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"index.html":           `<script src="/assets/index-aB_1.js"></script>`,
		"assets/index-aB_1.js": "export default 1",
		"assets/other.json":    "PRIVATE",
		"other.js":             "PRIVATE",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "private.js")
	if err := os.WriteFile(outside, []byte("PRIVATE"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "assets", "leak.js")); err != nil {
		t.Log("symlinks unavailable")
	}
	root, err := mountConsole(r, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	cases := []struct {
		path     string
		status   int
		contains string
	}{
		{"/", 200, "script"}, {"/console/roles", 200, "script"}, {"/assets/index-aB_1.js", 200, "export"},
		{"/healthz", 200, "ok"}, {"/api/missing", 404, "not_found"}, {"/assets/", 404, "not_found"},
		{"/assets/leak.js", 404, "not_found"}, {"/assets/other.json", 404, "not_found"}, {"/assets/../other.js", 404, "not_found"},
	}
	for _, tc := range cases {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) || strings.Contains(w.Body.String(), "PRIVATE") {
			t.Errorf("%s: status=%d unexpected response", tc.path, w.Code)
		}
		if tc.contains == "script" && (w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Cache-Control") != "no-store") {
			t.Error("entry policy")
		}
	}
}
