package domain

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestBuildBoundary(t *testing.T) {
	b := `[{"space":"lab","user":"ci","fingerprint":"SHA256:` + strings.Repeat("a", 43) + `"}]`
	for _, raw := range []string{strings.Replace(b, "ci", "root", 1), strings.Replace(b, "SHA256:", "", 1), strings.Replace(b, "space", "project", 1), b + b, "null"} {
		if _, err := Builders(raw); err == nil {
			t.Fatal(raw)
		}
	}
	if v, err := Builders(b); err != nil || len(v) != 1 {
		t.Fatal(err)
	}
	id := strings.Repeat("A", 26)
	if _, _, ok := Version(id + "@1"); !ok {
		t.Fatal(id)
	}
	for _, v := range []string{"@1", id, id + "@0", id + "@01", id + "@99999999999999999999"} {
		if _, _, ok := Version(v); ok {
			t.Fatal(v)
		}
	}
	p := api.BuildProfile{Name: "Test", ProjectID: "p", Machine: api.ProjectUse{ProjectID: "p", Purpose: "AUTOMATE", Field: "summary"}, Timeout: 30, Script: `test -e "$MATRESTRA_SECRET_FILE"`}
	if !ValidProfile(p) {
		t.Fatal(p)
	}
	for _, script := range []string{"token=plain", "echo https://a:b@example.test", "echo 'Bearer abc'", "password: value", "-----BEGIN PRIVATE KEY-----", "\x00"} {
		p.Script = script
		if ValidProfile(p) {
			t.Fatal(script)
		}
	}
}
