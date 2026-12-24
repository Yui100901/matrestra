package gitstore

import (
	"bytes"
	"fmt"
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
func TestLockedTrees(t *testing.T) {
	a, old, main := origin(t, "old")
	b, tagged, lib := origin(t, "tag")
	git(t, b, "tag", "-a", "v1", "-m", "release")
	commitFile(t, b, "version", "new")
	r := Registry{"main": main, "lib": lib}
	one := api.RepoSpec{Alias: "a", Origin: "main", Kind: "branch", Ref: "main", Directory: "src"}
	two := api.RepoSpec{Alias: "b", Origin: "lib", Kind: "tag", Ref: "v1", Directory: "dep"}
	left, err := r.Export(t.Context(), "east", one, nil)
	if err != nil || left.Pins[0].Commit != old {
		t.Fatal("branch", err)
	}
	right, err := r.Export(t.Context(), "east", two, nil)
	if err != nil || right.Pins[0].Commit != tagged {
		t.Fatal("tag", err)
	}
	locked, err := Archive(append(left.Files, right.Files...))
	if err != nil || !bytes.Contains(locked, []byte("dep/version")) || !bytes.Contains(locked, []byte("src/version")) {
		t.Fatal("archive", err)
	}
	commitFile(t, a, "version", "moved")
	one.Kind, one.Ref = "sha", old
	again, err := r.Export(t.Context(), "east", one, nil)
	if err != nil || string(again.Files[0].Data) != "old" {
		t.Fatal("moved ref", err)
	}
	fresh, err := Archive(append(again.Files, right.Files...))
	if err != nil || !bytes.Equal(fresh, locked) {
		t.Fatal("unstable lock")
	}
	one.Kind, one.Ref = "branch", "main"
	git(t, a, "update-index", "--add", "--cacheinfo", "160000,"+tagged+",shared")
	commitFile(t, a, ".gitmodules", "[submodule \"shared\"]\n path = shared\n url = "+lib.URL+"\n")
	if _, err = r.Export(t.Context(), "east", one, nil); err == nil {
		t.Fatal("unapproved submodule")
	}
	one.Submodules = []api.RepoModule{{Path: "shared", Origin: "lib"}}
	allowed, err := r.Export(t.Context(), "east", one, nil)
	if err != nil || len(allowed.Pins) != 2 || allowed.Pins[1].Commit != tagged {
		t.Fatal("reviewed gitlink", err)
	}
	one.Submodules[0].Origin = "main"
	if _, err = r.Export(t.Context(), "east", one, nil); err == nil {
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
	content := []byte("large-file-fixture")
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
	out, err := reg.Export(t.Context(), "east", pin, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range out.Files {
		if v.Path == "src/large.bin" && bytes.Equal(v.Data, content) {
			return
		}
	}
	t.Fatal("LFS content missing")
}
