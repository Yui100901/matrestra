package executor

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
)

func TestBuildWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	r := wire.Build{Timeout: 5, WorkspaceRoot: "~/工作区 A", Env: map[string]string{"MATRESTRA_PROJECT_ID": "project", "MATRESTRA_RUN_ID": "run"}, Script: `printf '%s' "$MATRESTRA_WORKSPACE" > "$MATRESTRA_OUTPUT"`}
	run := func() wire.Reply {
		t.Helper()
		var in, out bytes.Buffer
		if err := json.NewEncoder(&in).Encode(r); err != nil {
			t.Fatal(err)
		}
		if err := Build(&in, &out); err != nil {
			t.Fatal(err)
		}
		var result wire.Reply
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	root := filepath.Join(home, "工作区 A", "project")
	prior := ""
	for i := 0; i < 2; i++ {
		v := run()
		if v.Status != "success" || !strings.HasPrefix(v.Output, root+"/run-") || !strings.HasSuffix(v.Output, "/work") || prior == v.Output {
			t.Fatal(v)
		}
		if _, err := os.Stat(filepath.Dir(v.Output)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("workspace retained", err)
		}
		prior = v.Output
		if i == 0 {
			if err := os.WriteFile(filepath.Join(root, "keep"), []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	r.WorkspaceRoot = filepath.Dir(root)
	r.Script = "exit 63"
	if v := run(); v.Status != "failed" || v.Exit != 63 {
		t.Fatal(v)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 1 || entries[0].Name() != "keep" {
		t.Fatal(entries, err)
	}
	link := filepath.Join(home, "linked")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"~/linked/not-created", "/proc", "../not-created"} {
		r.WorkspaceRoot = name
		if v := run(); v.Status != "failed" || v.Failure != "workspace_unavailable" || v.Exit != -1 {
			t.Fatal(name, v)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "not-created")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	r.WorkspaceRoot = filepath.Dir(root)
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if v := run(); v.Failure != "workspace_unavailable" {
		t.Fatal(v)
	}
}

func TestBuildWorkspaceCleanupLeavesReplacedDirectories(t *testing.T) {
	r := wire.Build{Env: map[string]string{"MATRESTRA_PROJECT_ID": "project", "MATRESTRA_RUN_ID": "run"}, WorkspaceRoot: t.TempDir()}
	dir, cleanup, err := buildWorkspace(r)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cleanup != nil {
			cleanup()
		}
	}()
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cleanup()
	cleanup = nil
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("removed replacement", err)
	}
}
