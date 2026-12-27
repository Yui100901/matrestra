//go:build complete

package host

import (
	"crypto/x509"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Register the production adapters, but never launch a worker, process,
// remote connection or protocol probe. Secrets and paths are canaries.
func TestHostConfigurationSummary(t *testing.T) {
	h := newLab(t, installed()[2:]...)
	rt := newAccounts(t, h)
	server, _ := tlsFixture(t)
	client, _ := tlsFixtureFor(t, x509.ExtKeyUsageClientAuth)
	node, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "private_agent.js")
	if err = os.WriteFile(script, []byte("throw new Error('must never run')"), 0600); err != nil {
		t.Fatal(err)
	}
	build := "SHA256:" + strings.Repeat("a", 43)
	deploy := "SHA256:" + strings.Repeat("b", 43)
	for key, value := range map[string]string{
		"GIT_SOURCES":     `{"sensitive":{"url":"https://private.invalid/org/secret.git","repository":"org/secret","username":"hiddenuser"},"excluded":{"space":"hidden","url":"https://private.invalid/org/hidden","repository":"org/hidden"}}`,
		"BUILD_HOSTS":     `[{"space":"hidden","user":"builder","fingerprint":"` + build + `"},{"space":"east","user":"builder","fingerprint":"` + build + `"}]`,
		"DEPLOY_HOSTS":    `[{"space":"hidden","user":"deploy","fingerprint":"` + deploy + `","root":"/srv/private","stage":"test","revision":1},{"space":"east","user":"deploy","fingerprint":"` + deploy + `","root":"/srv/private","stage":"test","revision":1}]`,
		"CONTAINER_HOSTS": `[{"space":"hidden","project":"private","fingerprint":"` + deploy + `","engine":"private-engine","socket":"/run/private.sock","platform":"linux/amd64","revision":1},{"space":"east","project":"private","fingerprint":"` + build + `","engine":"private-east","socket":"/run/private.sock","platform":"linux/amd64","revision":1}]`,
		"AI_MODELS":       `[{"id":"hidden","model":"private","endpoint":"https://hidden.invalid/model","timeoutMs":3000}]`,
		"AGENT_PATH":      script, "AGENT_NODE": node,
		"OPS_COMMANDS": `{"hiddencommand":["/usr/bin/true"]}`, "OPS_ROOT": "/srv/private", "OPS_LIFECYCLE": "1",
		"MONITOR_CIDRS": "10.10.0.0/16,192.168.0.0/16",
		"GATEWAYS":      "192.0.2.1:1234,192.0.2.1:1234,192.0.2.2:2345",
		"GATEWAY_CA":    server.DeviceCert, "GATEWAY_CERT": client.DeviceCert, "GATEWAY_KEY": client.DeviceKey,
	} {
		t.Setenv("MATRESTRA_"+key, value)
	}
	checks := moduleChecks{}
	r := router(func() bool { return true })
	mountModules(r, h.Manager, checks)
	if err := mountFeatures(t.Context(), r, rt, startup{master: h.key, worker: work.NewWorker(h.bus), checks: checks, spaceChecks: h.Manager.SpaceChecks}); err != nil {
		t.Fatal(err)
	}
	// Read loaded policy, not arbitrary environment edits after startup.
	t.Setenv("MATRESTRA_DEPLOY_HOSTS", "")
	t.Setenv("MATRESTRA_AI_MODELS", "[]")
	want := map[string]int{"git_sources": 1, "build_hosts": 1, "deploy_hosts": 1, "container_hosts": 1, "model_catalog": 1,
		"ops_commands": 4, "ops_host_policies": 1, "extra_networks": 2, "gateways": 2,
		"node_runtime": -1, "agent_file": -1, "ops_root": -1, "ops_lifecycle": -1, "gateway_mtls": -1}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/modules", nil))
	if rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	for _, secret := range []string{"private", "hidden", "sensitive", "192.0.2.", "10.10.", "/srv/", "/usr/bin", "SHA256:", dir, ".pem", node} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Fatal("configuration escaped its adapter")
		}
	}
	var list []api.ModuleStatus
	if err = json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, m := range list {
		seen := make(map[string]bool)
		for _, check := range m.Checks {
			if seen[check.Code] {
				t.Errorf("duplicate configuration %s/%s", m.ID, check.Code)
			}
			seen[check.Code] = true
			n, ok := want[check.Code]
			if !ok {
				continue
			}
			if !check.Ready || (n < 0 && check.Count != nil) || (n >= 0 && (check.Count == nil || *check.Count != n)) {
				t.Errorf("bad readiness %s/%s", m.ID, check.Code)
			}
			delete(want, check.Code)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing checks", want)
	}
	h.now = h.now.Add(2 * time.Hour)
	if checks["actions"]()[1].Ready {
		t.Fatal("expired mTLS certificate presented as ready")
	}
	// Script readiness remains independent from the runtime and model directory.
	if err = os.WriteFile(script, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ai := checks["ai"]()
	if !ai[0].Ready || ai[1].Ready || !ai[2].Ready {
		t.Fatal("conflated AI checks")
	}
}
