package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDedicatedPolicy(t *testing.T) {
	policy := Policy{Space: "east", Project: "app", Fingerprint: "SHA256:" + strings.Repeat("A", 43), Socket: "/run/user/1000/docker.sock", Engine: "host-alpha", Platform: "linux/amd64", Revision: 1,
		Registry: &Registry{ID: "team", Host: "registry.example", Repository: "project/app", Username: "user", Credential: strings.Repeat("A", 26), Version: 1}}
	encode := func(p ...Policy) string { b, _ := json.Marshal(p); return string(b) }
	good := encode(policy)
	if _, err := Policies(good); err != nil {
		t.Fatal(err)
	}
	other := policy
	other.Fingerprint = "SHA256:" + strings.Repeat("B", 43)
	for _, input := range []string{"null", encode(policy, other), encode(policy, policy), strings.Replace(good, "/run/user/1000/docker.sock", "tcp://localhost:2375", 1),
		strings.Replace(good, "team", strings.Repeat("r", 120), 1),
		strings.Replace(good, "linux/amd64", "darwin/amd64", 1), strings.Replace(good, "registry.example", "user:password@registry.example", 1),
		strings.Replace(good, "project/app", "../../other", 1), strings.Replace(good, "revision", "unknown", 1)} {
		if _, err := Policies(input); err == nil {
			t.Fatal("untrusted or ambiguous configuration")
		}
	}
	second := policy
	second.Engine = "host-beta"
	if _, err := Policies(encode(policy, second)); err == nil {
		t.Fatal("reused fingerprint")
	}
	second.Fingerprint = other.Fingerprint
	r := *policy.Registry
	r.Host = "other.example"
	second.Registry = &r
	if _, err := Policies(encode(policy, second)); err == nil {
		t.Fatal("registry reference rebound across hosts")
	}
}
