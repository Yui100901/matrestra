//go:build iot || rooms || flows || complete

package host

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/control"
)

func openPath(op api.SceneOperation) string {
	return fmt.Sprintf("/open/v1/instances/%s/operations/%s/versions/%d/invocations", op.Ref.InstanceID, op.Ref.Key, op.Ref.Version)
}

func (w *clientWeb) openRequest(t *testing.T, token, path, key, body string) *http.Request {
	t.Helper()
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := w.request(t, method, path, body)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	return r
}
func (w *clientWeb) open(t *testing.T, token, path, key, body string) reply {
	t.Helper()
	return w.send(t, w.openRequest(t, token, path, key, body))
}
func (w *clientWeb) accepted(t *testing.T, token, path, key, body string) control.Accepted {
	t.Helper()
	var a control.Accepted
	r := w.open(t, token, path, key, body)
	r.expect(t, 202, &a)
	if a.ID == "" || a.StatusURL != "/open/v1/invocations/"+a.ID || a.AcceptedAt == 0 || r.header.Get("Location") != a.StatusURL {
		t.Fatal("acceptance and location")
	}
	return a
}

func (w *clientWeb) publicResult(t *testing.T, token string, a control.Accepted) control.Invocation {
	t.Helper()
	var v control.Invocation
	r := w.open(t, token, a.StatusURL, "", "")
	r.expect(t, 200, &v)
	if v.ID != a.ID || v.AcceptedAt != a.AcceptedAt || v.Outputs == nil || v.Targets == nil {
		t.Fatal("result shape")
	}
	r.private(t, token)
	return v
}

func (r reply) private(t *testing.T, values ...string) {
	t.Helper()
	for _, k := range append(values, `"graphId"`, `"runId"`, `"caller"`, `"nodeId"`, `"environment"`, `"action"`, `"subject"`, `"source"`, `"appId"`, `"projectId"`, `"bindingRevision"`, `"calls"`, `"actor"`) {
		if k != "" && strings.Contains(string(r.body), k) {
			t.Fatal("disclosed private fields")
		}
	}
}
