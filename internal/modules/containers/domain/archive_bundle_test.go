package domain

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"
)

func gzipArchive(t *testing.T, b []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	if _, err := z.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestArchiveBundleRoundTrip(t *testing.T) {
	a, b := sample(true), sample(true)
	b.Config = bytes.Replace(b.Config, []byte("amd64"), []byte("arm64"), 1)
	m, _ := ParseManifest(b.Manifest, Sum(b.Manifest))
	m.Config = Describe(Config, b.Config)
	b.Manifest, _ = json.Marshal(m)
	entries := []ArchiveEntry{{a, a.Pin("linux/amd64"), []string{"untrusted:tag"}}, {b, b.Pin("linux/arm64"), nil}}
	ctx := t.Context()
	var tarball bytes.Buffer
	if err := WriteArchiveBundle(ctx, &tarball, entries); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(tarball.Bytes(), []byte("untrusted")) {
		t.Fatal("trusted archive tag")
	}
	count := 0
	reader := tar.NewReader(bytes.NewReader(tarball.Bytes()))
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name == blobName(Sum(a.Layers[0])) {
			count++
		}
	}
	if count != 1 {
		t.Fatal("shared layer written", count)
	}
	for n, raw := range [][]byte{tarball.Bytes(), gzipArchive(t, tarball.Bytes())} {
		b, err := StageArchiveBundle(ctx, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if len(b.Entries) != 2 || b.Bytes != int64(len(raw)) || b.Digest != Sum(raw) || b.Gzip != (n == 1) {
			t.Fatal("archive identity")
		}
		for k, v := range b.Entries {
			if v.Pin != entries[k].Pin || v.Image.Verify(v.Pin) != nil {
				t.Fatal("bad pin", k)
			}
		}
		name := b.owner.staged.file.Name()
		if err := b.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err = os.Stat(name); !os.IsNotExist(err) {
			t.Fatal("retained temporary file")
		}
	}
	if _, err := StageUpload(ctx, bytes.NewReader(tarball.Bytes()), "linux/amd64"); err == nil {
		t.Fatal("multi-image archive read as single")
	}
	if err := WriteArchiveBundle(ctx, io.Discard, []ArchiveEntry{entries[0], entries[0]}); err == nil {
		t.Fatal("duplicate config accepted")
	}
}

func TestArchiveBundleInvalidInput(t *testing.T) {
	img := sample(false)
	ctx := t.Context()
	archive := func(extra string, kind byte, duplicate, omit bool) []byte {
		var dst bytes.Buffer
		tw := tar.NewWriter(&dst)
		add := func(name string, v []byte) {
			if err := WriteFile(tw, name, v, 0600); err != nil {
				t.Fatal(err)
			}
		}
		add("config.json", img.Config)
		if !omit {
			add("layer.tar", img.Layers[0])
		}
		rows := []row{{Config: "config.json", Layers: []string{"layer.tar"}, RepoTags: []string{"team/app:stable"}}}
		if duplicate {
			rows = append(rows, rows[0])
		}
		data, _ := json.Marshal(rows)
		add("manifest.json", data)
		if extra != "" {
			if kind == tar.TypeReg {
				add(extra, []byte("extra"))
			} else if err := tw.WriteHeader(&tar.Header{Name: extra, Typeflag: kind, Linkname: "elsewhere", Mode: 0600}); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		return dst.Bytes()
	}
	valid := archive("", 0, false, false)
	b, err := StageArchiveBundle(ctx, bytes.NewReader(valid))
	if err != nil || len(b.Entries[0].Tags) != 1 || b.Entries[0].Tags[0] != "team/app:stable" {
		t.Fatal("legacy docker-save", err)
	}
	b.Close()
	z := gzipArchive(t, valid)
	corrupt := append([]byte{}, z...)
	corrupt[len(corrupt)-1] ^= 1
	invalid := [][]byte{
		archive("manifest.json", tar.TypeReg, false, false), archive("", 0, true, false), archive("", 0, false, true),
		archive("../dir/", tar.TypeDir, false, false), archive("link", tar.TypeSymlink, false, false),
		append(append([]byte{}, z...), z...), z[:len(z)-1], corrupt, append(append([]byte{}, valid...), 1),
	}
	for _, path := range []string{"../bad", "/bad", "x/../bad", "C:/bad", "x\\bad", blobName(Sum(nil))} {
		invalid = append(invalid, archive(path, tar.TypeReg, false, false))
	}
	for k, raw := range invalid {
		if b, err := StageArchiveBundle(ctx, bytes.NewReader(raw)); err == nil {
			b.Close()
			t.Fatalf("case %d accepted", k)
		}
	}
	if b, err := stageArchiveBundle(ctx, bytes.NewReader(z), int64(len(valid)-1)); err == nil {
		b.Close()
		t.Fatal("expanded tar too large")
	}
	big := largeImage(t, 1<<20, true)
	defer big.Close()
	var payload bytes.Buffer
	if err := big.WriteArchive(ctx, &payload, big.Pin("linux/amd64")); err != nil {
		t.Fatal(err)
	}
	if b, err := stageArchiveBundle(ctx, bytes.NewReader(payload.Bytes()), 128<<10); err == nil {
		b.Close()
		t.Fatal("expanded inner layer too large")
	}
}
