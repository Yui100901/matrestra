package executor

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
)

func workspaceBuild(t *testing.T, r wire.Build, input []byte) (wire.Reply, []byte) {
	t.Helper()
	var in, out bytes.Buffer
	if err := json.NewEncoder(&in).Encode(r); err != nil {
		t.Fatal(err)
	}
	in.Write(input)
	if err := Build(&in, &out); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(&out)
	var v wire.Reply
	if err := header(reader, &v); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return v, data
}

func TestWorkspaceArchiveExclusionsAndReuse(t *testing.T) {
	req := wire.Build{Timeout: 6, Products: []api.BuildProduct{{Name: "snapshot", Kind: "directory", Path: "."}}, ExcludePaths: []string{"cache", "site/private", "skip.txt"},
		Script: `set -eu
mkdir -p .git/refs .matrestra .veyops .env.staging site/.git cache site/private site/empty cache-keep
for f in .git/config site/.git/index .lfsconfig .matrestra/id .veyops/control .env .env.staging/value site/.env.local site/.ENV cache/state site/private/value skip.txt
do
 printf 'excluded-fixture' > "$f"
done
ln -s ../site cache/alias
printf keep > cache-keep/a
printf keep > site/skip.txt
printf tool > site/tool
chmod +x site/tool
printf keep > .envrc`}
	v, data := workspaceBuild(t, req, nil)
	if v.Status != "success" || v.ProductCount != 1 || bytes.Contains(data, []byte("excluded-fixture")) || len(data) < 33 {
		t.Fatal("unexpected archive", v.Status, v.Failure)
	}
	frames, digest := data[:len(data)-32], hex.EncodeToString(data[len(data)-32:])
	var names []string
	m, err := domain.InspectDirectory(bytes.NewReader(frames), func(e domain.Entry, _ io.Reader) error {
		names = append(names, e.Path)
		if e.Path == "site/tool" && !e.Executable {
			t.Fatal("executable flag lost")
		}
		return nil
	})
	if err != nil || m.Digest != digest || m.Bytes != 16 ||
		!slices.Equal(names, []string{".envrc", "cache-keep", "cache-keep/a", "site", "site/empty", "site/skip.txt", "site/tool"}) {
		t.Fatal(err, m, names)
	}
	req.SourceWorkspace, req.SourceExcludes, req.WorkspaceDigest = true, req.ExcludePaths, digest
	// The new output's filter must not retroactively change input identity.
	req.ExcludePaths = []string{"absent"}
	req.Script = `set -eu
test -d site/empty
test -x site/tool
test ! -e site/.env.local
test ! -e cache
test "$(cat site/skip.txt)" = keep`
	reused, again := workspaceBuild(t, req, frames)
	if reused.Status != "success" || !bytes.Equal(data, again) {
		t.Fatal("changed immutable workspace", reused.Status, reused.Failure)
	}
	req.ExcludePaths = []string{"site/tool"}
	changed, next := workspaceBuild(t, req, frames)
	if changed.Status != "success" || bytes.Contains(next, []byte("site/tool")) || bytes.Equal(data, next) {
		t.Fatal("new output exclusion ignored", changed.Status)
	}
}

func TestWorkspaceArchiveRejectsUnsafeHistoricalEntries(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "executed")
	for _, name := range []string{".env.production", ".veyops", "private"} {
		var raw bytes.Buffer
		tree := domain.Content{Files: []domain.File{{Path: name, Data: []byte("ignored")}}}
		if err := tree.Encode(&raw); err != nil {
			t.Fatal(err)
		}
		m, err := domain.Inspect(bytes.NewReader(raw.Bytes()), "directory", nil)
		if err != nil {
			t.Fatal(err)
		}
		req := wire.Build{Timeout: 5, WorkspaceDigest: m.Digest, SourceWorkspace: true, SourceExcludes: []string{"private"},
			Env: map[string]string{"MATRESTRA_MARKER": marker}, Script: `printf ran > "$MATRESTRA_MARKER"`}
		v, _ := workspaceBuild(t, req, raw.Bytes())
		if _, err := os.Stat(marker); !os.IsNotExist(err) || v.Status != "failed" || v.Failure != "workspace_excluded" {
			t.Fatal("ran rejected workspace", name, v)
		}
	}
}

func TestWorkspaceArchiveKeepsExplicitOutputsExact(t *testing.T) {
	for _, p := range []api.BuildProduct{{Name: "explicit", Kind: "directory", Path: "assets"}, {Name: "explicit", Kind: "file", Path: "assets/.env.example"}} {
		req := wire.Build{Timeout: 5, Products: []api.BuildProduct{p}, Script: "mkdir assets; printf sample > assets/.env.example"}
		v, data := workspaceBuild(t, req, nil)
		if v.Status != "success" || !bytes.Contains(data, []byte("sample")) {
			t.Fatal("altered exact path", v)
		}
		req.ExcludePaths = []string{"assets"}
		var in, out bytes.Buffer
		if err := json.NewEncoder(&in).Encode(req); err != nil {
			t.Fatal(err)
		}
		if err := Build(&in, &out); err == nil {
			t.Fatal("accepted exclusion on exact output")
		}
	}
	req := wire.Build{Timeout: 5, Products: []api.BuildProduct{{Name: "workspace", Kind: "directory", Path: "."}}, Script: "ln -s outside alias"}
	v, _ := workspaceBuild(t, req, nil)
	if v.Status != "failed" || v.Failure != "product_capture" {
		t.Fatal("followed symlink outside excluded subtree", v)
	}
}
