package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestWorkspaceProfileExclusions(t *testing.T) {
	p := api.BuildProfile{
		Name: "job", ProjectID: "project", Script: "true", Timeout: 30,
		Machine:      api.ProjectUse{ProjectID: "project", Purpose: "AUTOMATE", Field: "summary"},
		Products:     []api.BuildProduct{{Name: "workspace", Kind: "directory", Path: "."}},
		ExcludePaths: []string{"out/cache", "local.key", "私有 目录"},
	}
	if !ValidProfile(p) {
		t.Fatal("valid exclusion list rejected")
	}
	f, err := WorkspacePaths(p.Products, p.ExcludePaths)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"out/cache", "local.key", "私有 目录", ".GIT", ".lfsconfig", "src/.VeYOps", "tools/.matrestra", "lib/.ENV", "src/.env.prod"} {
		if !f.Excludes(path) {
			t.Errorf("unexpected inclusion of %q", path)
		}
	}
	for _, path := range []string{"out/cache-keep", "other/out/cache", "LOCAL.KEY", "assets/.environment", "readme"} {
		if f.Excludes(path) {
			t.Errorf("unexpected exclusion of %q", path)
		}
	}
	for _, paths := range [][]string{{""}, {"."}, {"./out"}, {"a/../b"}, {".."}, {"a/"}, {"/tmp"}, {"a//b"}, {"a\\b"}, {"x:y"}, {"a/.git"}, {"cache/*.log"}, {"?x"}, {"token=x"}, {"abc\x00"}, {"x "}, {"x", "x"}} {
		p.ExcludePaths = paths
		if ValidProfile(p) {
			t.Errorf("invalid exclusions accepted: %q", paths)
		}
	}
	for _, product := range []api.BuildProduct{{Name: "assets", Kind: "directory", Path: "assets"}, {Name: "file", Kind: "file", Path: "settings.env"}} {
		p.Products = []api.BuildProduct{product}
		p.ExcludePaths = []string{"dist"}
		if ValidProfile(p) {
			t.Fatal("exclusions accepted on exact product")
		}
		p.ExcludePaths = nil
		f, err := WorkspacePaths(p.Products, nil)
		if !ValidProfile(p) || err != nil || f.Excludes(".env.example") {
			t.Fatal("exact collection changed")
		}
	}
}
