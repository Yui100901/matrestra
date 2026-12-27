package runner

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
)

type repeatSource struct{}

func (repeatSource) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	return len(p), nil
}

func TestArchiveWire(t *testing.T) {
	r := Request{Archive: strings.NewReader("not-in-control"), ArchiveSize: 14}
	raw, err := json.Marshal(r)
	if err != nil || bytes.Contains(raw, []byte("not-in-control")) {
		t.Fatal("included source in control")
	}
	wire, err := r.input()
	if err != nil {
		t.Fatal(err)
	}
	all, err := io.ReadAll(wire)
	if err != nil || string(all) != string(raw)+"\nnot-in-control" {
		t.Fatal("source framing", err)
	}
}

func TestLargeSourceSSH(t *testing.T) {
	c := linuxRunner(t)
	f, err := os.CreateTemp(t.TempDir(), "source")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	hash := sha256.New()
	tw := tar.NewWriter(io.MultiWriter(f, hash))
	largeHash := sha256.New()
	put := func(name string, n int64) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: n, Mode: 0755, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		var w io.Writer = tw
		if n > 1 {
			w = io.MultiWriter(tw, largeHash)
		}
		if _, err := io.CopyN(w, repeatSource{}, n); err != nil {
			t.Fatal(err)
		}
	}
	put("src/lfs.bin", (17<<20)+5)
	put("src/sub/thing", 1)
	put("dep/"+strings.Repeat("dir/", 135)+"leaf", 1)
	for i := range 4100 {
		put(fmt.Sprintf("src/f%05d", i), 1)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	n, err := f.Seek(0, io.SeekCurrent)
	if err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("set -eu\ntest -x src/sub/thing\ntest \"$(find dep -type f | wc -l)\" = 1\ntest \"$(find src -type f | wc -l)\" = 4102\necho '%x  src/lfs.bin' | sha256sum -c -\nprintf verified > \"$MATRESTRA_OUTPUT\"", largeHash.Sum(nil))
	r := New(contract.Task{}, api.BuildProfile{Script: script, Timeout: 30}, api.RepoLock{ID: "freeze", Bytes: n, Digest: fmt.Sprintf("%x", hash.Sum(nil))}, io.NewSectionReader(f, 0, n))
	out, err := Build(c, r, nil)
	if err != nil || out.Status != "success" || out.Output != "verified" {
		t.Fatal("build", err, out.Status, out.Failure, out.Log)
	}
}

type brokenArchive struct{}

func (brokenArchive) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestBrokenSourceRead(t *testing.T) {
	c := linuxRunner(t)
	r := New(contract.Task{}, api.BuildProfile{Script: "exit 0", Timeout: 5}, api.RepoLock{ID: "broken", Bytes: 2048, Digest: strings.Repeat("a", 64)}, brokenArchive{})
	out, err := Build(c, r, nil)
	if err != nil || out.Status != "failed" || out.Failure != "source_invalid" {
		t.Fatal(err, out)
	}
}

func TestSourceFailureBeforeExecution(t *testing.T) {
	for _, kind := range []string{"truncated", "checksum", "extra", "traversal", "link", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			c := linuxRunner(t)
			var raw bytes.Buffer
			tw := tar.NewWriter(&raw)
			h := tar.Header{Name: "src/file", Mode: 0644, Typeflag: tar.TypeReg}
			if kind == "traversal" {
				h.Name = "../outside"
			}
			if kind == "link" {
				h.Typeflag = tar.TypeSymlink
				h.Linkname = "../outside"
			}
			if err := tw.WriteHeader(&h); err != nil {
				t.Fatal(err)
			}
			if kind == "duplicate" {
				if err := tw.WriteHeader(&h); err != nil {
					t.Fatal(err)
				}
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			data := raw.Bytes()
			lock := api.RepoLock{ID: "snapshot", Bytes: int64(len(data)), Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
			switch kind {
			case "truncated":
				data = data[:len(data)-1]
			case "checksum":
				data[len(data)-1]++
			case "extra":
				data = append(data, 'z')
			}
			marker := t.TempDir() + "/ran"
			r := New(contract.Task{}, api.BuildProfile{Script: "touch \"$MATRESTRA_PARAM_MARKER\"", Timeout: 5}, lock, bytes.NewReader(data))
			r.Env["MATRESTRA_PARAM_MARKER"] = marker
			out, err := Build(c, r, nil)
			if err != nil || out.Status != "failed" || out.Exit != -1 || !strings.HasPrefix(out.Failure, "source_") {
				t.Fatal(kind, err, out)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("ran an invalid tree", err)
			}
		})
	}
}
