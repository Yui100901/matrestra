package executor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
)

func TestHistoryWorkspace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	token := filepath.Join(root, "receipt")
	req := wire.Build{Timeout: 5, Env: map[string]string{"MATRESTRA_PROJECT_ID": "proj", "MATRESTRA_RUN_ID": "run", "MATRESTRA_RECEIPT": token},
		Script: `set -eu
test -d empty
test -x tool
test "$(cat tool)" = ok
printf yes > "$MATRESTRA_RECEIPT"`}
	var stream bytes.Buffer
	tree := domain.Content{Files: []domain.File{{Path: "empty", Directory: true}, {Path: "tool", Executable: true, Data: []byte("ok")}}}
	if err := tree.Encode(&stream); err != nil {
		t.Fatal(err)
	}
	m, err := domain.Inspect(bytes.NewReader(stream.Bytes()), "directory", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.WorkspaceDigest = m.Digest
	test := func(r wire.Build, data []byte, ok bool) {
		t.Helper()
		var in, out bytes.Buffer
		if err := json.NewEncoder(&in).Encode(r); err != nil {
			t.Fatal(err)
		}
		in.Write(data)
		if err := Build(&in, &out); err != nil {
			t.Fatal(err)
		}
		var v wire.Reply
		if err := json.Unmarshal(out.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		got, e := os.ReadFile(token)
		if ok {
			if v.Status != "success" || string(got) != "yes" || e != nil {
				t.Fatal(v, e)
			}
		} else if !os.IsNotExist(e) || v.Status != "failed" || v.Failure != "source_invalid" {
			t.Fatal("must stop before script", v, e)
		}
	}
	bad := req
	bad.WorkspaceDigest = strings.Repeat("1", 64)
	test(bad, stream.Bytes(), false)
	bad = req
	bad.Pins = []api.RepoPin{{Alias: "app"}}
	test(bad, stream.Bytes(), false)
	test(req, append(bytes.Clone(stream.Bytes()), 0), false)
	test(req, stream.Bytes()[:stream.Len()-1], false)
	test(req, stream.Bytes(), true)
}
