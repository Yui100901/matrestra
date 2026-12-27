package domain

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestPhysicalLocksAndPolicies(t *testing.T) {
	v := Host{Space: "a", User: "ci", Fingerprint: "SHA256:" + strings.Repeat("a", 43), Stage: "test", Revision: 1, Root: "/srv/releases"}
	parse := func(hosts ...Host) error {
		raw, _ := json.Marshal(hosts)
		_, err := Hosts(string(raw), nil)
		return err
	}
	if parse(v) != nil {
		t.Fatal("test policy")
	}
	other := v
	other.Space = "b"
	if parse(v, other) != nil {
		t.Fatal("legitimate alias")
	}
	cfg := api.DeployConfig{ProjectID: "a", Service: "app", Machine: api.ProjectUse{Environment: "dev"}}
	first := v.Target(cfg, api.SSHBinding{})
	cfg.ProjectID = "b"
	cfg.Machine.Environment = "qa"
	second := other.Target(cfg, api.SSHBinding{})
	if Physical(first) != Physical(second) {
		t.Fatal("scope-local lock")
	}
	second.Path += "_other"
	if Physical(first) == Physical(second) {
		t.Fatal("unrelated destinations serialized")
	}
	other.Stage = "production"
	if parse(other) == nil {
		t.Fatal("production without health check")
	}
	other.Probe = "/usr/bin/health"
	if parse(other) != nil || parse(other, v) == nil {
		t.Fatal("ambiguous protection")
	}
	for _, root := range []string{"", "/", "/tmp", "/srv/../root", "/srv//x", "relative/path", "/srv/root/"} {
		other.Root = root
		if parse(other) == nil {
			t.Fatal("invalid root", root)
		}
	}
	raw, _ := json.Marshal([]Host{v})
	shared := []Builder{{Space: v.Space, User: "ci", Fingerprint: v.Fingerprint}}
	if _, err := Hosts(string(raw), shared); err != nil {
		t.Fatal("test host cannot build in same space", err)
	}
	production := other
	production.Space = v.Space
	protected, _ := json.Marshal([]Host{production})
	if _, err := Hosts(string(protected), shared); err == nil {
		t.Fatal("production host can build")
	}
	if _, err := Hosts(string(raw), []Builder{{Space: "x", User: "ci", Fingerprint: v.Fingerprint}}); err == nil {
		t.Fatal("cross-space build on a deployment host")
	}
}
