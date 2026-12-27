package target

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDescriptorAndNameUseSameTimestampPrecision(t *testing.T) {
	path := t.TempDir()
	d, err := Root(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err = os.WriteFile(filepath.Join(path, "sample"), []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	named, err := d.StatAt("sample")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(path, "sample"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	opened, err := Stat(f)
	if err != nil || !Same(named, opened) {
		t.Fatalf("named=%v opened=%v err=%v", named.Ctim, opened.Ctim, err)
	}
	opened.Ctim.Nsec ^= 1
	if Same(named, opened) {
		t.Fatal("missed a subsecond file change")
	}
}
