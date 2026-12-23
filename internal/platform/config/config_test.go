package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"data":"first","listen":"[::1]:5432"}`), 0600); err != nil {
		t.Fatal(err)
	}
	lookup := func(k string) (string, bool) { return "second", k == "MATRESTRA_DATA" }
	c, err := Load([]string{"--config", path}, lookup)
	if err != nil || filepath.Base(c.Data) != "second" || c.Listen != "[::1]:5432" {
		t.Fatal(c, err)
	}
	c, err = Load([]string{"--config", path, "--data", "third", "--listen", "127.0.0.1:3241"}, lookup)
	if err != nil || filepath.Base(c.Data) != "third" || c.Listen != "127.0.0.1:3241" {
		t.Fatal(c, err)
	}
	if err := os.WriteFile(path, []byte(`{"CANARY":"x"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--token=CANARY"}, {"--config", path}, {"--listen", "0.0.0.0:70000", "--data", "ok"}, {"--data", "foo", "--data", "CANARY"}, {"--listen", "CANARY", "--data", "x"}} {
		_, err := Load(args, func(string) (string, bool) { return "", false })
		if err == nil || strings.Contains(err.Error(), "CANARY") {
			t.Errorf("unsafe result %v", err)
		}
	}
}
