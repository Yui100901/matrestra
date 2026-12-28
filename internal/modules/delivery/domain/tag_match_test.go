package domain

import (
	"github.com/Yui100901/matrestra/api"
	"strings"
	"testing"
)

func TestReleaseTagPattern(t *testing.T) {
	for _, valid := range []string{"*", "SEMVER", "release/*", "rel-v*"} {
		if !ValidTagPattern(valid) {
			t.Errorf("rejected %q", valid)
		}
	}
	for _, invalid := range []string{"", "refs/tags/*", "v*.*", "a**", "no-star", "x/*/a*", "/root*", "x/../*", "release branch*", "semver", ".*"} {
		if ValidTagPattern(invalid) {
			t.Errorf("accepted %q", invalid)
		}
	}
	for _, tc := range []struct {
		name string
		yes  bool
	}{
		{"v1.2.0", true}, {"0.0.1", true}, {"3.4.5-0.9-alpha+ci.0001", true}, {"v3.0.0-rc.1+git123", true},
		{"V1.2.3", false}, {"v1", false}, {"01.2.3", false}, {"v1.02.3", false}, {"1.2.3-01", false},
		{"v1.2.3+bad..id", false}, {"v1.2.3-", false}, {"1.2.3.4", false},
	} {
		if matchTag("SEMVER", tc.name) != tc.yes {
			t.Errorf("tag %q", tc.name)
		}
	}
	if matchTag("release/*", "release-1") || !matchTag("release/*", "release/production") || matchTag("*", "../other") {
		t.Fatal("prefix or ref validation")
	}
}

func TestTriggerRefSelection(t *testing.T) {
	sha := strings.Repeat("a", 40)
	repo := api.RepoSpec{Alias: "app", Kind: "branch", Ref: "main"}
	for _, c := range []struct{ event, pattern, raw, tag, reason string }{
		{"push", "", `"ref":"refs/heads/main"`, "", ""},
		{"push", "*", `"ref":"refs/heads/main"`, "", "ignored"},
		{"push", "SEMVER", `"ref":"refs/tags/v0.2.1"`, "v0.2.1", ""},
		{"push", "", `"ref":"refs/tags/v0.2.1"`, "", "ignored"},
		{"create", "rel-*", `"ref_type":"tag","ref":"rel-3"`, "rel-3", ""},
		{"create", "*", `"ref_type":"branch","ref":"v1"`, "", "ignored"},
		{"create", "*", `"ref_type":"tag","ref":"../bad"`, "", "ignored"},
		{"delete", "*", `"ref":"refs/tags/v0.2.1"`, "", "event"},
	} {
		body := `{"repository":{"id":1,"full_name":"test/app"},"after":"` + sha + `","sha":"` + sha + `",` + c.raw + `}`
		v, reason := Push([]byte(body), 1, "test/app", repo, c.event, c.pattern)
		if reason != c.reason || reason == "" && (v.Alias != "app" || v.After != sha || v.Tag != c.tag) {
			t.Errorf("case %q %q: %q %q", c.event, c.raw, reason, v.Tag)
		}
	}
}
