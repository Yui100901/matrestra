package gitstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestBrowser(t *testing.T) {
	dir, previous, source := origin(t, "initial\n")
	git(t, dir, "tag", "-a", "v1.0", "-m", "first release")
	git(t, dir, "branch", "feature/demo")
	if err := os.Mkdir(filepath.Join(dir, "src"), 0700); err != nil {
		t.Fatal(err)
	}
	commitFile(t, dir, "src/demo.txt", "hello\npassword=test\n")
	head := commitFile(t, dir, "data.bin", "\x00binary")
	sources := Registry{"app": source}
	item := api.RepoSpec{Alias: "ui", Origin: "app", Kind: "branch", Ref: "main"}
	read := func(q api.RepoBrowse) api.RepoBrowser {
		t.Helper()
		q.ProjectID = "project"
		q.Revision = 1
		q.Alias = item.Alias
		got, err := sources.Browse(t.Context(), "space", item, nil, q)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	r := read(api.RepoBrowse{Action: "refs"})
	if len(r.Refs) != 3 || r.Failure != "" || r.Commit != head || r.Refs[2].Name != "v1.0" || r.Refs[2].Commit != previous ||
		r.DefaultBranch != "main" || r.Branches != 2 || r.Tags != 1 {
		t.Fatalf("refs %#v", r)
	}
	r = read(api.RepoBrowse{Action: "refs", RefType: "tag"})
	if len(r.Refs) != 1 || r.Refs[0].Commit != previous || r.Tags != 1 || r.Branches != 2 {
		t.Fatalf("tags %#v", r)
	}
	r = read(api.RepoBrowse{Action: "refs", Query: "FEATURE"})
	if len(r.Refs) != 1 || r.Refs[0].Name != "feature/demo" {
		t.Fatalf("search %#v", r)
	}
	r = read(api.RepoBrowse{Action: "commits"})
	if len(r.Commits) != 3 || r.Commits[2].Commit != previous || r.Commits[0].Commit != head || r.Commits[1].Author != "fixture" {
		t.Fatalf("log %#v", r)
	}
	r = read(api.RepoBrowse{Action: "tree"})
	if len(r.Entries) != 3 || r.Entries[1].Name != "src" || r.Entries[1].Kind != "directory" {
		t.Fatalf("tree %#v", r)
	}
	r = read(api.RepoBrowse{Action: "tree", Path: "src", Commit: head})
	if len(r.Entries) != 1 || r.Entries[0].Name != "demo.txt" {
		t.Fatalf("subtree %#v", r)
	}
	r = read(api.RepoBrowse{Action: "file", Path: "src/demo.txt", Commit: head})
	if r.Content != "hello\n[已脱敏]\n" || r.Binary || r.Truncated {
		t.Fatalf("file %#v", r)
	}
	r = read(api.RepoBrowse{Action: "file", Path: "data.bin"})
	if !r.Binary || r.Content != "" {
		t.Fatalf("binary %#v", r)
	}
	r = read(api.RepoBrowse{Action: "file", Path: "version", Kind: "tag", Ref: "v1.0"})
	if strings.TrimSpace(r.Content) != "initial" || r.Commit != previous {
		t.Fatalf("tag %#v", r)
	}
	r = read(api.RepoBrowse{Action: "file", Path: "version", Commit: previous})
	if r.Failure != "changed" || r.Content != "" {
		t.Fatalf("changed %#v", r)
	}
	r = read(api.RepoBrowse{Action: "tree", Kind: "branch", Ref: "missing"})
	if r.Failure != "reference" {
		t.Fatalf("missing branch %#v", r)
	}
}

func TestBrowserRestrictions(t *testing.T) {
	for _, path := range []string{"../bad", "/absolute", ".git/config", "bad\\path", "src:readme", "readme\n"} {
		if ValidBrowse(api.RepoBrowse{ProjectID: "p", Revision: 1, Alias: "app", Action: "file", Path: path}) {
			t.Fatal("allowed unexpected path")
		}
	}
	if browserFailure("fatal: Authentication failed for credential material") != "authentication" {
		t.Fatal("authentication failed")
	}
}

func TestMissingGitClient(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	sources := Registry{"app": {Space: "space", URL: "https://git.example.test/team/app.git", Repository: "team/app"}}
	result, err := sources.Connect(t.Context(), "space", nil, api.GitConnect{ProjectID: "project", Origin: "app"})
	if err != nil || result.Failure != "git_client" || len(result.Refs) > 0 {
		t.Fatal("missing Git treated as remote failure", result.Failure, err)
	}
	w, err := NewWorkspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	_, err = sources.Export(t.Context(), "space", api.RepoSpec{Alias: "app", Directory: "src", Origin: "app", Kind: "branch", Ref: "main"}, nil, w)
	if err != ErrGitClient {
		t.Fatal("missing Git during checkout", err)
	}
}
