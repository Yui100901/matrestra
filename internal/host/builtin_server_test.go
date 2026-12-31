package host

import (
	"errors"
	"reflect"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestBuiltinServerType(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, registrar, _ := h.operator(t, "registrar", "nodes.types", "nodes.create")
	_, reader, _ := h.operator(t, "reader", "nodes.read")
	_, writer, _ := h.operator(t, "designer", "nodes.types", "nodes.define")
	all, err := s.Types(registrar)
	if err != nil || len(all) != 1 || !all[0].Builtin || all[0].Kind != "server" || all[0].Version != 2 {
		t.Fatal(all, err)
	}
	b := all[0]
	if _, err := s.Publish(registrar, api.PublishNodeType{Definition: sampleType("新类型")}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("registration granted publication", err)
	}
	c := api.NodeChange{Action: "create", Name: "主机", TypeID: b.ID, Version: b.Version, Endpoints: []api.NodeEndpoint{}}
	if _, err := s.Save(reader, api.SaveNode{Change: c}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader created a server", err)
	}
	if _, err := s.Preview(registrar, c); err != nil {
		t.Fatal(err)
	}
	count := func(want int) {
		t.Helper()
		var n int
		if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM node_releases WHERE type_id=?", b.ID).Scan(&n); err != nil || n != want {
			t.Fatalf("materialized releases %d, want %d (%v)", n, want, err)
		}
	}
	count(0)
	for i := 0; i < 2; i++ {
		v, err := s.Save(registrar, api.SaveNode{Change: c})
		if err != nil || v.TypeID != b.ID || v.Kind != b.Kind {
			t.Fatal(v, err)
		}
		if _, err := s.Detail(registrar, api.NodeRef{ID: v.ID}); !errors.Is(err, access.ErrDenied) {
			t.Fatal("registration granted read access", err)
		}
		detail, err := s.Detail(reader, api.NodeRef{ID: v.ID})
		if err != nil || !reflect.DeepEqual(detail.Schema, b.Schema) {
			t.Fatal("pinned builtin release", err)
		}
		count(1)
	}
	copy := b
	copy.Builtin = false
	if _, err := s.Publish(writer, api.PublishNodeType{Definition: copy}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("allowed changing a system release", err)
	}
	copy.ID, copy.Version, copy.Builtin = "", 0, true
	if _, err := s.Publish(writer, api.PublishNodeType{Definition: copy}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("accepted forged builtin flag", err)
	}
	copy.Builtin = false
	custom, err := s.Publish(writer, api.PublishNodeType{Definition: copy})
	if err != nil || custom.ID == b.ID || custom.Builtin || custom.Name != b.Name {
		t.Fatal(custom, err)
	}
	all, err = s.Types(registrar)
	if err != nil || !reflect.DeepEqual(all, []api.NodeType{custom, b}) {
		t.Fatal("duplicate or ambiguous server types", err)
	}
	if legacy, err := s.Version(registrar, api.TypeRef{ID: b.ID, Version: 1}); err != nil || len(legacy.Schema.Properties) != 0 || len(b.Schema.Properties) != 8 {
		t.Fatal("immutable v1 or optional metrics missing", err)
	}
	if _, err := s.Version(registrar, api.TypeRef{ID: b.ID, Version: 3}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("resolved unknown version", err)
	}
}

func TestBuiltinServerKeepsCustomBindings(t *testing.T) {
	r := setupSSHFeatures(t, "127.0.0.1:2222", "tester", "local-fixture-only", nil, "nodes.groups")
	s, actor := nodeService(r.roleLab), r.actor
	ref := api.NodeRef{ID: r.binding.NodeID}
	legacy, err := s.Detail(actor, ref)
	if err != nil {
		t.Fatal(err)
	}
	saveGroup(t, s, actor, api.NodeGroup{Name: "已有组", Members: []api.NodePlacement{{ID: legacy.ID, Revision: legacy.Revision}}})
	custom := sampleType("服务器")
	custom.Kind = "server"
	if _, err := s.Publish(actor, api.PublishNodeType{Definition: custom}); err != nil {
		t.Fatal(err)
	}
	snapshot := func() []any {
		t.Helper()
		node, err := s.Detail(actor, ref)
		if err != nil {
			t.Fatal(err)
		}
		connection, err := r.svc.Detail(actor, ref)
		if err != nil {
			t.Fatal(err)
		}
		groups, err := s.Groups(actor)
		if err != nil || len(groups) != 1 {
			t.Fatal("missing group", err)
		}
		types, err := s.Types(actor)
		if err != nil || len(types) != 3 {
			t.Fatal("missing type", err)
		}
		return []any{node, connection, groups, types}
	}
	before := snapshot()
	for range 2 {
		_, err := s.Save(actor, api.SaveNode{Change: api.NodeChange{
			Action: "create", TypeID: "builtin.server", Version: 1, Name: "新服务器", Endpoints: []api.NodeEndpoint{},
		}})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, snapshot()) {
			t.Fatal("registering a built-in server changed a custom type, node, SSH binding or group")
		}
	}
}
