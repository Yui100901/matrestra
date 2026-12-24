package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

var objectQuery = api.ObjectQuery{Module: "notes"}

func (h *roleLab) ref(t *testing.T, name string) api.ObjectRef {
	t.Helper()
	me, err := h.s.Me(h.admin)
	if err != nil {
		t.Fatal(err)
	}
	return api.ObjectRef{Module: "notes", ID: me.Space.ID + "." + name}
}
func (h *roleLab) server(t *testing.T) *client {
	t.Helper()
	r := router(func() bool { return true })
	mountIdentity(t.Context(), r, h.s, h.Manager, nil)
	c := &client{t: t, server: httptest.NewTLSServer(r)}
	t.Cleanup(c.server.Close)
	return c
}
func (h *roleLab) effectCount(t *testing.T, permission string, want int) {
	t.Helper()
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM sample_actions WHERE permission=?", permission).Scan(&n); err != nil || n != want {
		t.Fatalf("%s effects=%d want=%d err=%v", permission, n, want, err)
	}
}
func (h *roleLab) runJob(t *testing.T, id, state string) {
	t.Helper()
	w := work.NewWorker(h.bus)
	h.s.RegisterObjectJobs(w)
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(t.Context())
	var got string
	if err := h.db.Read().QueryRow("SELECT state FROM jobs WHERE id=?", id).Scan(&got); err != nil || got != state {
		t.Fatalf("job state=%s expected=%s err=%v", got, state, err)
	}
}

func TestR2WholeTupleAcrossHTTPAndWorker(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "dual")
	alpha, beta := h.ref(t, "alpha"), h.ref(t, "beta")
	deploy := h.builtin(t, "test_deployer")
	bA := h.bind(t, m, deploy, scopeA)
	bB := h.bind(t, m, h.builtin(t, "developer"), scopeB)
	h.bus.Limit = 2 // one normal slot and one reserved for receipts
	c := h.server(t)
	_, token := c.send("/api/v1/login", api.Login{Space: "east", Handle: m.Handle, Password: testSecret + "-rotated"}, "", 200)
	const root = "/api/v1/objects/"
	raw, _ := c.send(root+"list", objectQuery, token, 200)
	var list []api.VisibleObject
	if err := json.Unmarshal(raw, &list); err != nil || len(list) != 1 || list[0].ID != beta.ID || list[0].Scope != scopeB ||
		len(list[0].Sources) != 1 || list[0].Sources[0].BindingID != bB.ID || bytes.Contains(raw, []byte(bA.ID)) {
		t.Fatal("scope or source leak", err)
	}
	raw, _ = c.send(root+"count", objectQuery, token, 200)
	var count api.ObjectCount
	if err := json.Unmarshal(raw, &count); err != nil || count.Count != 1 {
		t.Fatal(count, err)
	}
	raw, _ = c.send(root+"export", objectQuery, token, 200)
	var export []api.Object
	if err := json.Unmarshal(raw, &export); err != nil || len(export) != 1 || export[0] != list[0].Object || bytes.Contains(raw, []byte(bB.ID)) {
		t.Fatal("incorrect export", err)
	}
	c.send(root+"detail", beta, token, 200)
	c.send(root+"detail", alpha, token, 403)
	c.send(root+"detail", beta, "", 401)
	c.send(root+"deploy", beta, token, 403)
	c.send(root+"deploy", map[string]any{"module": "notes", "id": beta.ID, "scope": scopeA}, token, 400)
	c.send(root+"deploy", map[string]any{"module": "notes", "id": beta.ID, "permission": "notes.logs"}, token, 400)
	c.send(root+"list", api.ObjectQuery{Module: "reports"}, token, 403)
	raw, _ = c.send(root+"deploy", alpha, token, 200)
	var op api.Operation
	if err := json.Unmarshal(raw, &op); err != nil || len(op.Sources) != 1 || op.Sources[0].BindingID != bA.ID {
		t.Fatal("wrong job grant", err)
	}
	full, _ := c.send(root+"deploy", alpha, token, 429)
	var records int
	if !bytes.Contains(full, []byte("retry_later")) {
		t.Fatal("missing retry guidance")
	}
	if err := h.db.Read().QueryRow("SELECT (SELECT count(*) FROM jobs)+(SELECT count(*) FROM iam_operation_sources)").Scan(&records); err != nil || records != 2 {
		t.Fatal("rejected job left records", records, err)
	}
	h.runJob(t, op.ID, "done")
	h.effectCount(t, "notes.deploy", 1)

	// Both rows together describe B/test/B1/beta, but neither covers it.
	in := grant(m, deploy, api.Scope{Project: "B", Environment: "test", Node: "A1", Object: "*"})
	in.Scopes = append(in.Scopes, api.Scope{Project: "A", Environment: "test", Node: "B1", Object: "beta"})
	if _, err := h.s.Grant(h.admin, in); err != nil {
		t.Fatal(err)
	}
	if _, err := h.s.Deploy(ctx, beta); !errors.Is(err, app.ErrDenied) {
		t.Fatal("stitched two scopes", err)
	}
	if _, err := h.s.Deploy(h.admin, beta); !errors.Is(err, app.ErrDenied) {
		t.Fatal("delegation allowed execution", err)
	}
	h.toggle(t, false)
	for _, path := range []string{"list", "count", "export"} {
		c.send(root+path, objectQuery, token, 403)
	}
	c.send(root+"detail", beta, token, 403)
	c.send(root+"deploy", alpha, token, 403)
	h.effectCount(t, "notes.deploy", 1)
}

func TestObjectPolicyPrecedence(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "operator")
	for _, duty := range []string{"test_deployer", "device_operator"} {
		h.bind(t, m, h.builtin(t, duty), domain.Whole)
	}
	if _, err := h.s.Operate(ctx, h.ref(t, "alpha")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"beta", "blocked"} {
		if _, err := h.s.Operate(ctx, h.ref(t, name)); !errors.Is(err, app.ErrDenied) {
			t.Fatal("missing license or blocked trigger", name, err)
		}
	}
	for _, name := range []string{"gamma", "blocked"} {
		if _, err := h.s.Deploy(ctx, h.ref(t, name)); !errors.Is(err, app.ErrDenied) {
			t.Fatal("production or blocked trigger", name, err)
		}
	}
	h.effectCount(t, "notes.operate", 1)
	h.effectCount(t, "notes.deploy", 0)
}
