package gitstore

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=fixture", "GIT_COMMITTER_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.test", "GIT_COMMITTER_EMAIL=fixture@example.test")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(args[0], err, string(data))
	}
	return strings.TrimSpace(string(data))
}
func origin(t *testing.T, body string) (string, string, Origin) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "--initial-branch=main")
	sha := commitFile(t, dir, "version", body)
	name := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		name = "/" + name
	}
	return dir, sha, Origin{URL: (&url.URL{Scheme: "file", Path: name}).String(), Repository: "example/project"}
}
func commitFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "--", name)
	git(t, dir, "commit", "-q", "-m", "fixture")
	return git(t, dir, "rev-parse", "HEAD")
}
func workspace(t testing.TB) *Workspace {
	t.Helper()
	w, err := NewWorkspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Close)
	return w
}

func TestLockedTrees(t *testing.T) {
	w := workspace(t)

	a, old, main := origin(t, "old")
	b, tagged, lib := origin(t, "tag")
	git(t, b, "tag", "-a", "v1", "-m", "release")
	commitFile(t, b, "version", "new")
	r := Registry{"main": main, "lib": lib}
	one := api.RepoSpec{Alias: "a", Origin: "main", Kind: "branch", Ref: "main", Directory: "src"}
	two := api.RepoSpec{Alias: "b", Origin: "lib", Kind: "tag", Ref: "v1", Directory: "dep"}
	left, err := r.Export(t.Context(), "east", one, nil, w)
	if err != nil || left[0].Commit != old {
		t.Fatal("branch", err)
	}
	right, err := r.Export(t.Context(), "east", two, nil, w)
	if err != nil || right[0].Commit != tagged {
		t.Fatal("tag", err)
	}
	var stored bytes.Buffer
	err = w.Archive(&stored)
	locked := stored.Bytes()
	if err != nil || !bytes.Contains(locked, []byte("dep/version")) || !bytes.Contains(locked, []byte("src/version")) {
		t.Fatal("archive", err)
	}
	commitFile(t, a, "version", "moved")
	one.Kind, one.Ref = "sha", old
	next := workspace(t)
	again, err := r.Export(t.Context(), "east", one, nil, next)
	if err != nil || again[0].Commit != old {
		t.Fatal("moved ref", err)
	}
	if _, err = r.Export(t.Context(), "east", two, nil, next); err != nil {
		t.Fatal(err)
	}
	var fresh bytes.Buffer
	if err := next.Archive(&fresh); err != nil || !bytes.Equal(fresh.Bytes(), locked) || !bytes.Contains(locked, []byte("old")) {
		t.Fatal("unstable lock", err)
	}
	one.Kind, one.Ref = "branch", "main"
	git(t, a, "update-index", "--add", "--cacheinfo", "160000,"+tagged+",shared")
	commitFile(t, a, ".gitmodules", "[submodule \"shared\"]\n path = shared\n url = "+lib.URL+"\n")
	if _, err = r.Export(t.Context(), "east", one, nil, workspace(t)); err == nil {
		t.Fatal("unapproved submodule")
	}
	one.Submodules = []api.RepoModule{{Path: "shared", Origin: "lib"}}
	allowed, err := r.Export(t.Context(), "east", one, nil, workspace(t))
	if err != nil || len(allowed) != 2 || allowed[1].Commit != tagged {
		t.Fatal("reviewed gitlink", err)
	}
	one.Submodules[0].Origin = "main"
	if _, err = r.Export(t.Context(), "east", one, nil, workspace(t)); err == nil {
		t.Fatal("URL mismatch")
	}
}
func TestSourceBoundary(t *testing.T) {
	for _, p := range []string{"", "../x", "/x", "a/../x", "C:/x", "x/.git/config", "x/.LfSconfig", "x\\y"} {
		if domain.Relative(p) {
			t.Fatal(p)
		}
	}
	for _, v := range []string{"--help", "a..b", "a//b", "x.lock", "ref^", "x~3"} {
		if domain.ValidRef("branch", v) {
			t.Fatal(v)
		}
	}
	if !domain.Overlap("App", "app/lib") {
		t.Fatal("overlap")
	}
	if _, err := Parse(`{"team":{"url":"https://u:p@host/org/git","repository":"org/git"}}`); err == nil {
		t.Fatal("URL credential")
	}
	if _, err := Parse(`{"team":{"url":"https://git.example.test/org/git.git","repository":"org/git"}}`); err != nil {
		t.Fatal("source", err)
	}
}

func TestLocalLFS(t *testing.T) {
	if _, err := exec.LookPath("git-lfs"); err != nil {
		t.Skip("git-lfs not installed")
	}
	dir, _, src := origin(t, "meta")
	content := bytes.Repeat([]byte("large-file-fixture"), 1<<20)
	hash := Digest(content)
	target := filepath.Join(dir, ".git", "lfs", "objects", hash[:2], hash[2:4], hash)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0600); err != nil {
		t.Fatal(err)
	}
	commitFile(t, dir, ".gitattributes", "*.bin filter=lfs diff=lfs merge=lfs -text\n")
	commitFile(t, dir, "large.bin", fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", hash, len(content)))
	reg := Registry{"demo": src}
	pin := api.RepoSpec{Alias: "source", Origin: "demo", Kind: "branch", Ref: "main", Directory: "src", LFS: true}
	w := workspace(t)
	if _, err := reg.Export(t.Context(), "east", pin, nil, w); err != nil {
		t.Fatal(err)
	}
	for _, v := range w.files {
		if v.name == "src/large.bin" && v.size == int64(len(content)) {
			h := sha256.New()
			if _, err := io.Copy(h, io.NewSectionReader(w.f, v.offset, v.size)); err == nil && fmt.Sprintf("%x", h.Sum(nil)) == hash {
				return
			}
		}
	}
	t.Fatal("LFS content missing")
}
