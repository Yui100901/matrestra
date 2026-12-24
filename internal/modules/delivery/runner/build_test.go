package runner

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
)

func TestBuildEnvironment(t *testing.T) {
	s := contract.Task{Step: "a", Iteration: 2, Run: api.GraphRun{Source: "MANUAL", Parent: "parent"},
		Ports:      []api.GraphPort{{Name: "normal", Kind: "text"}, {Name: "missing", Kind: "text"}, {Name: "x-y", Kind: "integer"}, {Name: "cred", Kind: "credential"}, {Name: "tests", Kind: "multi"}},
		Parameters: []api.GraphValue{{Name: "normal", Value: ""}, {Name: "x-y", Value: "0"}, {Name: "cred", Value: "hidden@2"}, {Name: "tests", Value: `["foo"]`}},
	}
	r := New(s, api.BuildProfile{}, api.RepoLock{Pins: []api.RepoPin{{Alias: "ui", Commit: "ui-commit"}, {Alias: "api", Commit: "api-commit"}}}, nil)
	raw, err := json.Marshal(r)
	if err != nil || bytes.Contains(raw, []byte("hidden")) || strings.Contains(string(raw), "missing") || len(r.Parameters) != 3 {
		t.Fatal(string(raw), err)
	}
	if _, ok := r.Env["MATRESTRA_PARAM_normal"]; !ok || r.Env["MATRESTRA_UPSTREAM_RUN_ID"] != "parent" || r.Env["MATRESTRA_REPO_UI_COMMIT"] != "ui-commit" || r.Env["MATRESTRA_REPO_API_COMMIT"] != "api-commit" {
		t.Fatal(r.Env)
	}
	for _, k := range []string{"tests", "x-y", "cred", "missing"} {
		if _, ok := r.Env["MATRESTRA_PARAM_"+k]; ok {
			t.Fatal(k)
		}
	}
}
func TestLinuxShell(t *testing.T) {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		t.Skip("requires non-root Linux")
	}
	for _, tc := range []struct{ script, status, value, secret string }{
		{`if (echo fail >"$MATRESTRA_MANIFEST") 2>/dev/null; then exit 1; fi
 printf ok >"$MATRESTRA_OUTPUT"`, "success", "ok", ""},
		{`ln -s /etc/hosts "$MATRESTRA_OUTPUT"`, "failed", "", ""},
		{`cat "$MATRESTRA_SECRET_FILE"; cat "$MATRESTRA_SECRET_FILE" >"$MATRESTRA_OUTPUT"`, "success", "", "not-for-output"},
		{`exit 7`, "failed", "", ""},
		{`sleep 10`, "timeout", "", ""},
	} {
		raw, _ := json.Marshal(Request{Script: tc.script, Env: map[string]string{}, Timeout: 1, Secret: []byte(tc.secret)})
		cmd := exec.Command("python3", "-I", "-c", program)
		cmd.Stdin = bytes.NewReader(raw)
		var out Reply
		b, err := cmd.CombinedOutput()
		if err != nil || json.Unmarshal(b, &out) != nil || out.Status != tc.status || out.Output != tc.value || tc.secret != "" && out.Log != "" {
			t.Fatal(string(b), err)
		}
	}
}
