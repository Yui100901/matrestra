package hostpolicy

import "testing"

func TestProductionPolicyCoversAliases(t *testing.T) {
	hosts := []Host{{Space: "other", Stage: "production", Fingerprint: "physical"}}
	for _, kind := range []string{"command", "write", "restart", "offline", "container", "unknown"} {
		if AllowsOperation(hosts, "physical", kind) {
			t.Fatal(kind)
		}
	}
	if !AllowsOperation(hosts, "physical", "read") || !AllowsOperation(hosts, "unrelated", "write") {
		t.Fatal("incorrect scope")
	}
}
