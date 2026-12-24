package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func TestR6ObjectGrantsRecheckedAtExecution(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "test-runner")
	ref := h.ref(t, "alpha")
	r := h.create(t, "部署并查看", "notes.logs", "notes.deploy")
	deploy := func() api.Operation {
		t.Helper()
		op, err := h.s.Deploy(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		return op
	}
	revoke := func(b api.Binding) {
		t.Helper()
		if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
			t.Fatal(err)
		}
	}
	deny := func() {
		t.Helper()
		if out, err := h.s.ExportObjects(ctx, objectQuery); !errors.Is(err, app.ErrDenied) || out != nil {
			t.Fatal("export survived", err)
		}
		if out, err := h.s.Object(ctx, ref); !errors.Is(err, app.ErrDenied) || out.Sources != nil {
			t.Fatal("source survived", err)
		}
	}
	first := h.bind(t, m, r, scopeA)
	second := h.bind(t, m, r, scopeA)
	op := deploy()
	if len(op.Sources) != 2 {
		t.Fatal("missing independent grant")
	}
	revoke(first)
	out, err := h.s.Object(ctx, ref)
	if err != nil || len(out.Sources) != 1 || out.Sources[0].BindingID != second.ID || out.Sources[0].RoleRevision != r.Revision {
		t.Fatal("untraceable independent source", err)
	}
	h.runJob(t, op.ID, "done")
	op = deploy()
	revoke(second)
	deny()
	// An unrelated grant issued after submission cannot revive this job.
	newBinding := h.bind(t, m, r, scopeA)
	h.runJob(t, op.ID, "failed")
	op = deploy()
	edit := revision(r)
	edit.State = "disabled"
	r, err = h.s.UpdateRole(h.admin, edit)
	if err != nil {
		t.Fatal(err)
	}
	deny()
	h.runJob(t, op.ID, "failed")
	revoke(newBinding)
	edit = revision(r)
	edit.State = "active"
	r, err = h.s.UpdateRole(h.admin, edit)
	if err != nil {
		t.Fatal(err)
	}
	in := grant(m, r, scopeA)
	in.EndsAt = h.now.Add(time.Minute).UnixMilli()
	if _, err := h.s.Grant(h.admin, in); err != nil {
		t.Fatal(err)
	}
	op = deploy()
	h.now = h.now.Add(time.Minute)
	deny()
	h.runJob(t, op.ID, "failed")
	h.bind(t, m, r, scopeA)
	op = deploy()
	h.now = h.now.Add(time.Millisecond)
	afterEnable := deploy()
	if err := h.s.UpdateMember(h.admin, api.UpdateMember{ID: m.ID, Revision: m.Revision, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	h.runJob(t, op.ID, "failed")
	if err := h.s.UpdateMember(h.admin, api.UpdateMember{ID: m.ID, Revision: m.Revision + 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	// Re-enabling a member does not revive previously scheduled work.
	h.runJob(t, afterEnable.ID, "failed")
	h.effectCount(t, "notes.deploy", 1)
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action='job.reject' AND outcome='denied'").Scan(&n); err != nil || n != 5 {
		t.Fatal("missing denial evidence", n, err)
	}
}

func TestSpaceLocalSourcesAndAudit(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "auditor")
	if _, err := h.s.Audit(ctx); !errors.Is(err, app.ErrDenied) {
		t.Fatal("implicit audit", err)
	}
	local := h.ref(t, "beta")
	h.bind(t, m, h.builtin(t, "audit_viewer"), domain.Whole)
	b := h.bind(t, m, h.builtin(t, "developer"), domain.Whole)
	caps, err := h.s.Capabilities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	points := map[string]bool{}
	for _, id := range caps.Permissions {
		points[id] = true
	}
	for _, obj := range caps.Objects {
		for _, id := range append(slices.Clone(obj.Actions), obj.Conditional...) {
			points[id] = true
		}
	}
	if len(points) == 0 || len(points) != len(caps.Labels) {
		t.Fatal("permission names must match visible actions")
	}
	for _, item := range caps.Labels {
		if !points[item.ID] || item.Label == "" {
			t.Fatal("unexpected permission name", item.ID)
		}
		delete(points, item.ID)
	}
	other, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "other", Name: "另一个空间"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := h.s.Switch(h.admin, api.SwitchSpace{ID: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	west := app.WithSession(t.Context(), token)
	foreign, err := h.s.CreateRole(west, api.RoleCreate{Name: "隔离日志", Permissions: []string{"notes.logs"}})
	if err != nil {
		t.Fatal(err)
	}
	fake := api.ObjectRef{Module: "notes", ID: other.ID + ".beta"}
	if data, err := h.s.Object(ctx, fake); !errors.Is(err, app.ErrDenied) || data.Sources != nil {
		t.Fatal("foreign object", err)
	}
	entry, err := h.s.Object(ctx, local)
	if err != nil || len(entry.Sources) != 1 || entry.Sources[0].BindingID != b.ID {
		t.Fatal("missing local source", err)
	}
	c := h.server(t)
	_, key := c.send("/api/v1/login", api.Login{Space: "east", Handle: m.Handle, Password: testSecret + "-rotated"}, "", 200)
	denied, _ := c.send("/api/v1/objects/detail", fake, key, 403)
	raw, _ := c.send("/api/v1/iam/audit", nil, key, 200)
	var records []api.AuditEntry
	if err := json.Unmarshal(raw, &records); err != nil || !slices.ContainsFunc(records, func(r api.AuditEntry) bool { return r.Target == b.ID && r.Action == "binding.create" }) {
		t.Fatal("missing space evidence", err)
	}
	for _, secret := range []string{foreign.ID, other.ID, foreign.Name, token, "principal", "actor", "cause"} {
		if bytes.Contains(raw, []byte(secret)) || bytes.Contains(denied, []byte(secret)) {
			t.Fatal("foreign data or internal identifier")
		}
	}
}

func TestR7PrerequisiteChangesFailClosed(t *testing.T) {
	h := rolesFixture(t)
	member, ctx := h.account(t, "writer")
	r := h.create(t, "写入数据", "notes.read", "notes.write", "notes.logs")
	h.bind(t, member, r, domain.Whole)
	def, err := module.Parse(notes.Bundle.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range def.Permissions {
		switch p.ID {
		case "notes.read":
			def.Permissions[i].Version++
		case "notes.logs":
			def.Permissions[i].Requires = []string{"notes.monitor"}
			// A new dependency must not be satisfied by another role.
			def.Permissions[i].Duties = nil
		}
	}
	h.bind(t, member, h.builtin(t, "monitor"), domain.Whole)
	bundles := slices.Clone(h.bundles)
	bundles[2].Manifest, err = json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	upgraded, err := app.New(h.bus, bundles)
	if err != nil {
		t.Fatal(err)
	}
	me, err := upgraded.Me(ctx)
	if err != nil || slices.Contains(me.Permissions, "notes.write") || slices.Contains(me.Permissions, "notes.read") {
		t.Fatal("stale prerequisite authorized write", err)
	}
	if _, err := upgraded.Object(ctx, h.ref(t, "alpha")); !errors.Is(err, app.ErrDenied) {
		t.Fatal("stitched dependency", err)
	}
}

func TestProviderIsolationAndVersionChecks(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "viewer")
	h.bind(t, m, h.create(t, "查看日志", "notes.logs"), domain.Whole)
	bundles := slices.Clone(h.bundles)
	bad := *notes.Bundle.Objects
	bundles[2].Objects = &bad
	bad.Deploy = bad.Read
	if _, err := app.New(h.bus, bundles); !errors.Is(err, app.ErrInvalid) {
		t.Fatal("weaker point accepted", err)
	}
	bad = *notes.Bundle.Objects
	bad.List = func(ctx context.Context, tx *sql.Tx, space string) ([]module.Target, error) {
		items, err := notes.Bundle.Objects.List(ctx, tx, space)
		items[len(items)-1].Space = "different"
		return items, err
	}
	s, err := app.New(h.bus, bundles)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := s.Objects(ctx, objectQuery); !errors.Is(err, app.ErrDenied) || out != nil {
		t.Fatal("accepted broken adapter", err)
	}
	bundles[2] = notes.Bundle
	def, err := module.Parse(notes.Bundle.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range def.Permissions {
		if p.ID == "notes.logs" {
			def.Permissions[i].Version++
		}
	}
	bundles[2].Manifest, err = json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	s, err = app.New(h.bus, bundles)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Object(ctx, h.ref(t, "beta")); !errors.Is(err, app.ErrDenied) {
		t.Fatal("stale capability", err)
	}
}
