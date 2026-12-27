package executor

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/ops/wire"
)

func TestConfinedArchive(t *testing.T) {
	root := workspace(t)
	if err := os.Symlink("/tmp", root+"/alias"); err != nil {
		t.Fatal(err)
	}
	name := "image-" + strings.Repeat("A", 26) + ".tar"
	body := []byte("opaque binary\x00bytes")
	run := func(path string, commit, changed bool) error {
		req := wire.Archive{Root: root, Path: path, Digest: "sha256:" + digest(body), Bytes: int64(len(body))}
		if changed {
			req.Digest = "sha256:" + digest(nil)
		}
		var input, output bytes.Buffer
		if err := json.NewEncoder(&input).Encode(req); err != nil {
			t.Fatal(err)
		}
		input.Write(body)
		if commit {
			input.WriteByte(1)
		}
		return Archive(&input, &output)
	}
	for _, path := range []string{"../" + name, "alias/" + name, "image.tar", "missing/" + name, "/tmp/" + name} {
		if run(path, true, false) == nil {
			t.Fatal("path accepted", path)
		}
	}
	if run(name, false, false) == nil || run(name, true, true) == nil {
		t.Fatal("missing grant or wrong digest accepted")
	}
	if err := run(name, true, false); err != nil {
		t.Fatal(err)
	}
	if run(name, true, false) == nil {
		t.Fatal("overwrote prior archive")
	}
	data, err := os.ReadFile(root + "/" + name)
	if err != nil || !bytes.Equal(data, body) {
		t.Fatal("archive changed", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 2 {
		t.Fatal("staging file retained", err)
	}
}
