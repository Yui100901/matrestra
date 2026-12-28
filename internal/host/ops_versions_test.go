package host

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestOpsSavedVersionsAndScope(t *testing.T) {
	r := operations(t)
	d := api.OpsDefinition{Name: "第一版", Kind: "command", Command: "uptime", Nodes: []string{"a"}, Batches: []int{1}, Threshold: 1}
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	old := r.plan(t)
	d = old
	d.Nodes = []string{"b"}
	for i := 2; i <= 21; i++ {
		d.Name = fmt.Sprintf("新版-%d", i)
		applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
		d.Revision++
	}
	cursor := api.OpsRef{ID: old.ID}
	first, err := r.svc.Versions(r.actor, cursor)
	if err != nil || !first.More || len(first.Items) != 20 || first.Items[0].Revision != 21 || first.Items[19].Revision != 2 || first.Items[0].CreatedAt != r.now.UnixMilli() {
		t.Fatal("versions", first, err)
	}
	last, err := r.svc.Versions(r.actor, first.Items[19].OpsRef)
	if err != nil || last.More || len(last.Items) != 1 || last.Items[0].OpsRef != old.OpsRef {
		t.Fatal("older version lost at page boundary", last, err)
	}
	copy, err := r.svc.Version(r.actor, old.OpsRef)
	if err != nil || !reflect.DeepEqual(copy, old) {
		t.Fatal("wrong historical content", copy, err)
	}
	if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: "save", Definition: copy}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("historical revision overwrote the current plan", err)
	}
	copy.OpsRef = api.OpsRef{}
	if p, err := r.svc.Preview(r.actor, api.OpsChange{Action: "run", Definition: copy}); err != nil || !p.RequiresConfirmation || len(r.calls) != 0 {
		t.Fatal("historical command bypassed preflight", p, err)
	}
	if _, err := r.svc.Version(r.actor, cursor); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("missing version", err)
	}
	_, other, _ := r.operator(t, "other-operator", "ops.read")
	if _, err := r.svc.Version(other, old.OpsRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("another member read version", err)
	}
	me, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	role := r.create(t, "one-ops-host", "ops.read")
	binding := r.bind(t, me.Member, role, nodes.Scope(api.Node{ID: "b", Kind: "server"}))
	page, err := r.svc.Versions(r.actor, cursor)
	if err != nil || page.More || len(page.Items) != 20 {
		t.Fatal("hidden older version leaked in cursor", page, err)
	}
	if _, err = r.svc.Version(r.actor, old.OpsRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("historical nodes no longer visible", err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, me.Member, role, nodes.Scope(api.Node{ID: "a", Kind: "server"}))
	if _, err = r.svc.Version(r.actor, old.OpsRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("current plan no longer visible", err)
	}
	if page, err = r.svc.Versions(r.actor, cursor); !errors.Is(err, access.ErrDenied) || len(page.Items) != 0 {
		t.Fatal("directory leaked inaccessible plan", err)
	}
}
