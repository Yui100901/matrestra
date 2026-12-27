package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestInspectLargeTree(t *testing.T) {
	var raw bytes.Buffer
	h := sha256.New()
	h.Write([]byte("tree-v1\x00"))
	prefix := ""
	for range 65 {
		prefix += "directory"
		if err := (Entry{Path: prefix, Directory: true}).Header(&raw); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(h, "D\x00%s\x00", prefix)
		prefix += "/"
	}
	for i := range 2051 {
		p := fmt.Sprintf("%s%04d", prefix, i)
		if err := (Entry{Path: p, Size: 1, Executable: true}).Header(&raw); err != nil {
			t.Fatal(err)
		}
		raw.WriteByte(byte(i))
		fmt.Fprintf(h, "X\x00%s\x00%x\x00", p, sha256.Sum256([]byte{byte(i)}))
	}
	_ = End(&raw)
	data := raw.Bytes()
	m, err := Inspect(&raw, "directory", nil)
	if err != nil || m.Bytes != 2051 || m.Entries != 2116 || m.Digest != hex.EncodeToString(h.Sum(nil)) || m.Executable || EndOfStream(&raw) != nil {
		t.Fatal(m, err)
	}
	if _, err := Inspect(bytes.NewReader(data[:len(data)-1]), "directory", nil); err == nil {
		t.Fatal("missing end")
	}
}

func TestInspectLegacyIdentity(t *testing.T) {
	for _, tc := range []struct {
		kind  string
		files []File
	}{
		{"file", []File{{Executable: true, Data: []byte("program")}}},
		{"directory", []File{}},
		{"directory", []File{{Path: "empty", Directory: true}, {Path: "src", Directory: true}, {Path: "src/app", Executable: true, Data: []byte("x")}}},
	} {
		c := Content{Files: tc.files}
		var raw bytes.Buffer
		if err := c.Encode(&raw); err != nil {
			t.Fatal(err)
		}
		m, err := Inspect(&raw, tc.kind, nil)
		if err != nil || EndOfStream(&raw) != nil {
			t.Fatal(err)
		}
		c.Digest = m.Digest
		if n, ok := c.Verify(tc.kind); !ok || n != m.Bytes {
			t.Fatal("digest compatibility", m)
		}
	}
	for _, tc := range []struct {
		kind  string
		files []File
	}{
		{"file", []File{}},
		{"file", []File{{Path: "named", Data: []byte("bad")}}},
		{"directory", []File{{Path: "missing/path", Data: []byte("bad")}}},
		{"directory", []File{{Path: "b", Directory: true}, {Path: "a", Directory: true}}},
		{"directory", []File{{Path: "a", Directory: true}, {Path: "a", Directory: true}}},
		{"directory", []File{{Path: "../escape", Directory: true}}},
	} {
		var raw bytes.Buffer
		_ = (Content{Files: tc.files}).Encode(&raw)
		if _, err := Inspect(&raw, tc.kind, nil); err == nil {
			t.Fatal("admitted invalid structure", tc)
		}
	}
}

func TestInspectExecutable(t *testing.T) {
	for _, mode := range []bool{false, true} {
		var raw bytes.Buffer
		if err := (Entry{Executable: mode, Size: 3}).Header(&raw); err != nil {
			t.Fatal(err)
		}
		raw.WriteString("abcE")
		var dst strings.Builder
		m, err := Inspect(&raw, "file", &dst)
		if mode && (err != nil || dst.String() != "abc" || m.Bytes != 3 || m.Digest != digest([]byte("abc"))) || !mode && (err == nil || dst.Len() != 0) {
			t.Fatal(err, m, dst.String())
		}
	}
}

func BenchmarkArtifactInspect(b *testing.B) {
	for _, n := range []int64{1 << 20, 65 << 20} {
		b.Run(fmt.Sprint(n>>20, "MiB"), func(b *testing.B) {
			part := bytes.Repeat([]byte("a"), 1<<20)
			var header bytes.Buffer
			_ = (Entry{Size: n}).Header(&header)
			b.ReportAllocs()
			b.SetBytes(n)
			for b.Loop() {
				src := []io.Reader{bytes.NewReader(header.Bytes())}
				for range n >> 20 {
					src = append(src, bytes.NewReader(part))
				}
				src = append(src, strings.NewReader("E"))
				m, err := Inspect(io.MultiReader(src...), "file", nil)
				if err != nil || m.Bytes != n {
					b.Fatal(err, m)
				}
			}
		})
	}
}
