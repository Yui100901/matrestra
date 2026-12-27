package gitstore

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func TestStreamLargeTree(t *testing.T) {
	// Real Git objects, with a >2 MiB NUL-delimited listing, without
	// requiring thousands of physical files or long Windows filenames.
	dir, sha, source := origin(t, "git-data")
	g := repo{root: dir, origin: source}
	objects, _, err := g.tree(t.Context(), sha)
	if err != nil || len(objects) != 1 {
		t.Fatal("git data", err)
	}
	var input strings.Builder
	const count = 9000
	for i := range count {
		fmt.Fprintf(&input, "100755 blob %s\t%s%05d\n", objects[0].sha, strings.Repeat("k", 199), i)
	}
	raw, err := g.command(t.Context(), input.String(), 128, "mktree")
	if err != nil {
		t.Fatal(err)
	}
	sha = strings.TrimSpace(string(raw))
	all, _, err := g.tree(t.Context(), sha)
	if err != nil || len(all) != count {
		t.Fatal("listing", len(all), err)
	}
	w := workspace(t)
	prefix := strings.Repeat("deeper/", 80) + "src"
	if err := g.blobs(t.Context(), sha, all, prefix, true, w); err != nil || w.Count() != count {
		t.Fatal("capture", w.Count(), err)
	}
	rd, wr := io.Pipe()
	defer rd.Close()
	go func() { _ = wr.CloseWithError(w.Archive(wr)) }()
	tr := tar.NewReader(rd)
	for i := range count {
		h, err := tr.Next()
		if err != nil || h.Name != prefix+"/"+all[i].name || h.Mode != 0755 || h.Size != 8 {
			t.Fatal("header", i, err)
		}
		b, err := io.ReadAll(tr)
		if err != nil || string(b) != "git-data" {
			t.Fatal("content", i, err)
		}
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatal("end", err)
	}
	if _, err := rd.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal("producer", err)
	}
}

func TestArchiveInterleavedNamesAndFailures(t *testing.T) {
	w := workspace(t)
	scratch := w.f.Name()
	for _, name := range []string{"source/b", "dep/a", "source/b-1"} {
		if err := w.add(name, 0644, 1, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	var old, streamed bytes.Buffer
	tw := tar.NewWriter(&old)
	for _, name := range []string{"dep/a", "source/b", "source/b-1"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0644, Typeflag: tar.TypeReg, Size: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Archive(&streamed); err != nil || !bytes.Equal(old.Bytes(), streamed.Bytes()) {
		t.Fatal("legacy tar changed", err)
	}
	if err := w.Archive(failingSink{}); !errors.Is(err, ErrArchive) {
		t.Fatal("full", err)
	}
	if err := w.add("src/../oops", 0644, 0, strings.NewReader("")); err != ErrTree {
		t.Fatal(err)
	}
	if err := w.add("src/broken", 0644, 10, strings.NewReader("x")); err != ErrObject {
		t.Fatal(err)
	}
	if err := w.add("SOURCE/b/file", 0644, 1, strings.NewReader("n")); err != nil {
		t.Fatal(err)
	}
	if err := w.Archive(io.Discard); err != ErrTree {
		t.Fatal("file ancestor", err)
	}
	w.Close()
	if _, err := os.Stat(scratch); !os.IsNotExist(err) {
		t.Fatal("scratch retained", err)
	}
}

type failingSink struct{}

func (failingSink) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestNoCheckoutCardinalityLimit(t *testing.T) {
	set := api.RepoSet{ProjectID: "project"}
	for i := range 12 {
		spec := api.RepoSpec{Alias: fmt.Sprintf("repo%d", i), Directory: fmt.Sprintf("d%d/", i) + strings.Repeat("a/", 260) + "src", Origin: "src", Kind: "branch", Ref: "main"}
		for j := range 10 {
			spec.Submodules = append(spec.Submodules, api.RepoModule{Path: fmt.Sprintf("dep%d", j), Origin: "dep"})
		}
		set.Items = append(set.Items, spec)
	}
	if !domain.ValidSet(set) {
		t.Fatal("old checkout limit")
	}
	set.Items[11].Submodules[9].Path = "dep7/child"
	if domain.ValidSet(set) {
		t.Fatal("overlapping gitlinks")
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func BenchmarkSourceSpool(b *testing.B) {
	for _, mib := range []int64{1, 65} {
		b.Run(fmt.Sprintf("%dMiB", mib), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(mib << 20)
			for b.Loop() {
				w, err := NewWorkspace(context.Background())
				if err != nil {
					b.Fatal(err)
				}
				err = w.add("src/blob", 0644, mib<<20, zeros{})
				if err == nil {
					err = w.Archive(io.Discard)
				}
				w.Close()
				if err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
