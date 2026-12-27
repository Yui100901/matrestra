package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestServerInventoryAndGroups(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, writer, _ := h.operator(t, "infra", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups")
	_, reader, _ := h.operator(t, "reader", "nodes.read")
	_, creator, _ := h.operator(t, "registrar", "nodes.types", "nodes.create")
	other := addNode(t, s, writer, nodeType(t, s, writer, "设备"), "温控器")
	c := api.NodeChange{Action: "create", Name: "数据库", Version: 1, TypeID: "builtin.server", Endpoints: []api.NodeEndpoint{{Transport: "ssh", Label: "SSH", Host: "host.example", Port: 22, Capabilities: []string{}}}}
	in := api.SaveServer{SaveNode: api.SaveNode{Change: c}, Profile: api.ServerProfile{Tags: []string{"db", "DB"}}}
	if _, err := s.SaveServer(creator, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("duplicate tag", err)
	}
	in.Profile.Tags = []string{"db", "华东"}
	n, err := s.SaveServer(creator, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Servers(creator); !errors.Is(err, access.ErrDenied) {
		t.Fatal("creation must not grant read", err)
	}
	list, err := s.Servers(reader)
	if err != nil || len(list) != 1 || list[0].ID != n.ID || list[0].Profile.Revision != 1 || len(list[0].Profile.Tags) != 2 || list[0].Endpoints[0].Host != "host.example" {
		t.Fatal("server directory", list, err)
	}
	edit := api.SaveServer{SaveNode: api.SaveNode{Change: api.NodeChange{Action: "profile", ID: n.ID, Revision: n.Revision}}, Profile: list[0].Profile}
	edit.Profile.Description = "新备注"
	if _, err = s.SaveServer(reader, edit); !errors.Is(err, access.ErrDenied) {
		t.Fatal("inadequate permission", err)
	}
	if after, err := s.SaveServer(writer, edit); err != nil || after != n {
		t.Fatal("tag edits invalidated SSH", after, err)
	}
	if _, err = s.SaveServer(writer, edit); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale metadata", err)
	}
	g := saveGroup(t, s, writer, api.NodeGroup{Servers: true, Name: "批量服务器", Members: []api.NodePlacement{}})
	if !g.Servers {
		t.Fatal("empty group lost marker")
	}
	g.Members = []api.NodePlacement{{ID: other.ID, Revision: other.Revision}}
	if _, err = s.GroupPreview(writer, g); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("accepted non-server", err)
	}
	g.Members = []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}
	saved := saveGroup(t, s, writer, g)
	all, err := s.Groups(writer)
	if err != nil || len(all) != 1 || !all[0].Servers || all[0].Members[0].ID != n.ID {
		t.Fatal("not a server group", all, err)
	}
	saved.Servers = false
	saved.Name = "降级"
	if _, err = s.GroupPreview(writer, saved); !errors.Is(err, access.ErrConflict) {
		t.Fatal("removed server-only constraint", err)
	}
}
