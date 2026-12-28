package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryRuntimeInheritanceAndConflict(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure", "projects.manage")
	id := h.set.ProjectID
	q := api.DeliveryRuntimeQuery{ProjectID: id}
	read := func() api.DeliveryRuntime {
		t.Helper()
		d, err := h.svc.ExecutionSettings(h.actor, q)
		if err != nil || !d.Editable || d.ProjectID != id {
			t.Fatal(d, err)
		}
		return d
	}
	orig := read()
	if orig.Effective != (api.DeliveryOptions{Parallel: 1, WorkspaceRoot: "/tmp", BuildTimeout: 300}) || orig.Defaults != orig.Effective {
		t.Fatal(orig)
	}
	g := api.DeliveryRuntimeChange{Values: api.DeliveryOptions{Parallel: 6, WorkspaceRoot: "~/work dir", BuildTimeout: 420}}
	if _, err := h.svc.SaveExecutionSettings(h.actor, g); !errors.Is(err, access.ErrDenied) {
		t.Fatal("project cannot set defaults", err)
	}
	global, err := h.svc.SaveExecutionSettings(h.admin, g)
	if err != nil || global.Revision != 1 || global.Effective != g.Values {
		t.Fatal(global, err)
	}
	if _, err := h.svc.SaveExecutionSettings(h.admin, g); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale system settings", err)
	}
	orig.Values.Parallel = 2
	if _, err := h.svc.SaveExecutionSettings(h.actor, orig.DeliveryRuntimeChange); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale inherited settings", err)
	}
	next := read()
	if next.Effective != g.Values || next.DefaultRevision != 1 || next.Revision != 0 {
		t.Fatal(next)
	}
	for _, invalid := range []api.DeliveryOptions{{WorkspaceRoot: "/"}, {WorkspaceRoot: "~/"}, {WorkspaceRoot: "$HOME/a"}, {WorkspaceRoot: "/app/../bin"}, {WorkspaceRoot: "/dev/fd"}, {WorkspaceRoot: "./test"}, {WorkspaceRoot: "/tmp//dir"}, {WorkspaceRoot: "/tmp/ ;"}, {Parallel: -1}, {Parallel: 101}, {BuildTimeout: -5}, {BuildTimeout: 1801}} {
		change := next.DeliveryRuntimeChange
		change.Values = invalid
		if _, err := h.svc.SaveExecutionSettings(h.actor, change); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(invalid, err)
		}
	}
	if read() != next {
		t.Fatal("invalid request changed settings")
	}
	next.Values = api.DeliveryOptions{Parallel: 2}
	saved, err := h.svc.SaveExecutionSettings(h.actor, next.DeliveryRuntimeChange)
	if err != nil || saved.Revision != 1 || saved.Effective.Parallel != 2 || saved.Effective.WorkspaceRoot != g.Values.WorkspaceRoot || saved.Values.WorkspaceRoot != "" {
		t.Fatal(saved, err)
	}
	if _, err := h.svc.SaveExecutionSettings(h.actor, next.DeliveryRuntimeChange); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale project settings", err)
	}
	global.Values = api.DeliveryOptions{Parallel: 10, BuildTimeout: 64}
	if _, err := h.svc.SaveExecutionSettings(h.admin, global.DeliveryRuntimeChange); err != nil {
		t.Fatal(err)
	}
	changed := read()
	if changed.Effective != (api.DeliveryOptions{Parallel: 2, WorkspaceRoot: "/tmp", BuildTimeout: 64}) {
		t.Fatal(changed)
	}
	changed.Values = api.DeliveryOptions{}
	reset, err := h.svc.SaveExecutionSettings(h.actor, changed.DeliveryRuntimeChange)
	if err != nil || reset.Effective != reset.Defaults || reset.Effective.Parallel != 10 || reset.Revision != 2 {
		t.Fatal(reset, err)
	}
	if again, err := h.svc.SaveExecutionSettings(h.actor, reset.DeliveryRuntimeChange); err != nil || again != reset {
		t.Fatal(again, err)
	}
	if _, err := h.svc.ExecutionSettings(h.actor, api.DeliveryRuntimeQuery{ProjectID: "missing"}); err == nil {
		t.Fatal("read missing project")
	}
	if h.sends != 0 {
		t.Fatal("unexpected remote activity")
	}
}

func TestDeliveryRuntimeReadAccess(t *testing.T) {
	h := newDelivery(t, "projects.manage")
	v, err := h.svc.ExecutionSettings(h.actor, api.DeliveryRuntimeQuery{ProjectID: h.set.ProjectID})
	if err != nil || v.Editable || v.Effective.Parallel != 1 {
		t.Fatal(v, err)
	}
	v.Values.Parallel = 7
	if _, err := h.svc.SaveExecutionSettings(h.actor, v.DeliveryRuntimeChange); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing delivery.configure", err)
	}
	if _, err := h.svc.ExecutionSettings(h.actor, api.DeliveryRuntimeQuery{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing platform.modules", err)
	}
}
