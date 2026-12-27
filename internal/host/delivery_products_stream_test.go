//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
)

// Isolated SSH fixtures only. Inspect on the actual destination without
// ever retrieving the large file as a diagnostic response.
func TestOptInP4LargeProducts(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test", "prod1"}, "delivery.artifacts", "delivery.deploy", "delivery.targets", "delivery.request", "delivery.execute", "delivery.rollback")
	_, reviewer, _ := b.operator(t, "reviewer", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	b.policy("test", "test", "")
	b.policy("prod1", "production", "/usr/local/bin/check-release")
	service := "large" + strings.ToLower(rand.Text())
	dst := b.target(t, "test", service)
	prod := b.target(t, "prod1", service)
	p := b.profile(t, api.BuildProfile{Name: "跨机大产物", Timeout: 60, Products: []api.BuildProduct{{Name: "binary", Path: "app", Kind: "file"}, {Name: "site", Path: "public", Kind: "directory"}}, Script: `set -eu
printf 'A\n' > app
truncate -s 68157441 app
chmod +x app
python3 - <<'PY'
from pathlib import Path
root = Path("public")
(root / "empty").mkdir(parents=True)
for i in range(2050):
    (root / str(i)).write_bytes(b"s")
deep = root.joinpath(*(["directory"] * 65))
deep.mkdir(parents=True)
file = deep / "probe"
file.write_bytes(b"test")
file.chmod(0o700)
PY`})
	items := b.products(t, p)
	file, site := items[0], items[1]
	if file.Bytes != 68157441 || !file.Executable || site.Entries != 2117 || site.Bytes != 2054 {
		t.Fatal("product metadata", file.Bytes, site.Entries, site.Bytes)
	}
	var raw, ref []byte
	if err := b.db.Read().QueryRowContext(t.Context(), "SELECT result FROM delivery_builds WHERE space_id=? AND id=?", b.space, file.BuildID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var result api.BuildResult
	if json.Unmarshal(raw, &result) != nil || result.Status != "success" || result.Progress == nil || result.Progress.Completed != 2 || result.Progress.Received <= file.Bytes+site.Bytes || result.Failure != "" {
		t.Fatal("incomplete progress", result.Progress)
	}
	if err := b.db.Read().QueryRowContext(t.Context(), "SELECT content FROM delivery_artifacts WHERE space_id=? AND id=?", b.space, file.ID).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if n, _, err := blob.Describe(ref); err != nil || n <= file.Bytes {
		t.Fatal("inline or empty body", len(ref), err)
	}
	t.Log("large product", file.Bytes, "directory entries", site.Entries, "received", result.Progress.Received, "database reference", len(ref))
	record := b.schedule(t, dst, site)
	b.worker.Cycle(t.Context())
	if out := b.deployment(t, record, "success"); out.After.Digest != site.Digest {
		t.Fatal("directory digest changed")
	}
	var checked bool
	if err := b.machines["test"].helper(`import json,sys,os
from pathlib import Path
root=Path("/srv/releases")/json.load(sys.stdin)/"current"
f=root.joinpath(*(["directory"]*65))/"probe"
json.dump((root/"empty").is_dir() and os.access(f,os.X_OK) and f.read_bytes()==b"test",sys.stdout)`, service, &checked); err != nil || !checked {
		t.Fatal("deep paths", err)
	}
	first := b.runRelease(t, reviewer, releaseInput(file.ID, "", prod), "success")
	bad := b.products(t, b.profile(t, api.BuildProfile{Name: "失败探针", Products: p.Products[:1], Script: "printf B >app"}))[0]
	paused := b.runRelease(t, reviewer, releaseInput(bad.ID, "", prod), "paused")
	restored := b.runRelease(t, reviewer, releaseInput(file.ID, first.ID, prod), "success")
	if restored.Targets[0].Before.Slot != paused.Targets[0].ID || restored.Targets[0].After.Digest != file.Digest {
		t.Fatal("wrong rollback")
	}
	var actual string
	if err := b.machines["prod1"].helper(`import json,sys,hashlib,os
from pathlib import Path
f=Path("/srv/releases")/json.load(sys.stdin)/"current"
with f.open("rb") as r:
    digest=hashlib.file_digest(r,"sha256").hexdigest()
json.dump(str(f.stat().st_size)+":"+str(os.access(f,os.X_OK))+":"+digest,sys.stdout)`, service, &actual); err != nil || actual != fmt.Sprint(file.Bytes, ":True:", file.Digest) {
		t.Fatal("rollback on disk", actual, err)
	}
}
