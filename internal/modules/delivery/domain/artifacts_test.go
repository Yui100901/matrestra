package domain

import (
	"github.com/Yui100901/matrestra/api"
	"testing"
)

func TestProductDigests(t *testing.T) {
	p := []api.BuildProduct{{Kind: "file", Name: "binary", Path: "out/file"}, {Kind: "directory", Name: "tree", Path: "static"}}
	if !Products(p) {
		t.Fatal(p)
	}
	for _, invalid := range []api.BuildProduct{{Kind: "directory", Name: "x", Path: "../path"}, {Kind: "file", Name: "x", Path: "out"}, {Kind: "file", Name: "binary", Path: "other"}, {Kind: "file", Name: "x", Path: "out/file/child"}, {Kind: "image", Name: "x", Path: "other"}} {
		if Products([]api.BuildProduct{p[0], invalid}) {
			t.Fatal(invalid)
		}
	}
	raw := []byte("fixture")
	d := digest(raw)
	f := Content{Files: []File{{Data: raw}}, Digest: d}
	if n, ok := f.Verify("file"); !ok || n != 7 {
		t.Fatal(n, ok)
	}
	c := Content{Files: []File{{Path: "a", Directory: true}, {Path: "a/b", Executable: true, Data: raw}}, Digest: digest([]byte("tree-v1\x00D\x00a\x00X\x00a/b\x00" + d + "\x00"))}
	if n, ok := c.Verify("directory"); !ok || n != 7 {
		t.Fatal(n, ok)
	}
	for _, f := range []File{{Path: "a/b", Data: raw}, {Path: "../b", Data: raw}, {Path: "a", Data: raw}, {Path: "b/x", Data: raw}} {
		v := Content{Digest: c.Digest, Files: []File{c.Files[0], f}}
		if _, ok := v.Verify("directory"); ok {
			t.Fatal(f.Path)
		}
	}
	raw[0] = 'x'
	if _, ok := f.Verify("file"); ok {
		t.Fatal("changed file")
	}
	if _, ok := c.Verify("directory"); ok {
		t.Fatal("changed subtree")
	}
}
