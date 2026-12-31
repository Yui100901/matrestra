package config

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMetricsToken(t *testing.T) {
	path := t.TempDir()
	data, web := filepath.Join(path, "data"), filepath.Join(path, "web")
	for _, root := range []string{data, web} {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	c := Config{Data: data, WebDir: web, KeyFile: filepath.Join(path, "primary")}
	if err := Keygen(c.KeyFile); err != nil {
		t.Fatal(err)
	}
	master, err := c.Key()
	if err != nil {
		t.Fatal(err)
	}
	if v, err := c.MetricsToken(master); err != nil || v != nil {
		t.Fatal("unexpected default")
	}
	deny := func(file string) {
		t.Helper()
		c.MetricsTokenFile = file
		if v, err := c.MetricsToken(master); err == nil || v != nil || strings.Contains(err.Error(), path) {
			t.Fatal("unsafe metrics credential or error")
		}
	}
	deny(c.KeyFile)
	deny(filepath.Join(path, "absent"))
	for _, root := range []string{data, web} {
		file := filepath.Join(root, "secret")
		if err := Keygen(file); err != nil {
			t.Fatal(err)
		}
		deny(file)
	}
	c.MetricsTokenFile = filepath.Join(path, "monitor")
	contents, _ := os.ReadFile(c.KeyFile)
	if err := os.WriteFile(c.MetricsTokenFile, contents, 0600); err != nil {
		t.Fatal(err)
	}
	deny(c.MetricsTokenFile)
	if err := os.Remove(c.MetricsTokenFile); err != nil {
		t.Fatal(err)
	}
	if err := Keygen(c.MetricsTokenFile); err != nil {
		t.Fatal(err)
	}
	if v, err := c.MetricsToken(master); err != nil || len(v) != 32 || bytes.Equal(v, master) {
		t.Fatal("independent metrics credential")
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(c.MetricsTokenFile, 0644); err != nil {
			t.Fatal(err)
		}
		deny(c.MetricsTokenFile)
	}
	lookup := func(k string) (string, bool) { return "monitor", k == "MATRESTRA_METRICS_TOKEN_FILE" }
	if got, e := Load([]string{"--data", data}, lookup); e != nil || got.MetricsTokenFile != "monitor" {
		t.Fatal("environment option")
	}
	if got, e := Load([]string{"--data", data, "--metrics-token-file", "other"}, lookup); e != nil || got.MetricsTokenFile != "other" {
		t.Fatal("flag option")
	}
}
