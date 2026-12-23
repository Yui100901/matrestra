package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestKeyFile(t *testing.T) {
	root := t.TempDir()
	c := Config{Data: filepath.Join(root, "db"), KeyFile: filepath.Join(root, "key")}
	if _, err := c.Key(); err == nil {
		t.Fatal("missing key")
	}
	if err := Keygen(c.KeyFile); err != nil {
		t.Fatal(err)
	}
	k, err := c.Key()
	if err != nil || len(k) != 32 {
		t.Fatal(err)
	}
	if err := Keygen(c.KeyFile); err == nil {
		t.Fatal("key overwritten")
	}
	other, err := c.Key()
	if err != nil || !slices.Equal(k, other) {
		t.Fatal("key changed")
	}
	if err := os.Mkdir(c.Data, 0700); err != nil {
		t.Fatal(err)
	}
	c.KeyFile = filepath.Join(c.Data, "key")
	if err := Keygen(c.KeyFile); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Key(); err == nil {
		t.Fatal("key in database tree")
	}
}
