package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	links "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestInventoryDirectSavesAndRetries(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	member, actor, grant := h.operator(t, "keeper", "nodes.types", "nodes.define", "nodes.create", "nodes.groups", "nodes.read", "nodes.manage")
	ty := nodeType(t, s, actor, "温控器")
	create := api.SaveNode{RequestID: nodeCreationKey, Change: api.NodeChange{
		Action: "create", Name: "一楼", TypeID: ty.ID, Version: 1,
		Endpoints: []api.NodeEndpoint{{Label: "主连接", Transport: "https", Host: "node.test", Port: 443, Capabilities: []string{"action.reset"}}},
	}}
	empty := api.SaveNodeGroup{RequestID: nodeCreationKey, Group: api.NodeGroup{Name: "灯组", Members: []api.NodePlacement{}}}
	n := oneInventoryWrite(t, func() (api.Node, error) { return s.Save(actor, create) })
	g := oneInventoryWrite(t, func() (api.NodeGroup, error) { return s.GroupSave(actor, empty) })
	if n.ID == "" || g.ID == "" || n.ID == g.ID || n.Revision != 1 || g.Revision != 1 || len(g.Members) != 0 {
		t.Fatal("scoped creation key or empty group")
	}
	if _, err := s.Freeze(actor, g); !errors.Is(err, access.ErrConflict) {
		t.Fatal("froze an empty group", err)
	}
	before, err := s.Detail(actor, api.NodeRef{ID: n.ID})
	if err != nil || len(before.Endpoints) != 1 {
		t.Fatal(err)
	}
	rename := api.NodeChange{Action: "update", ID: n.ID, Revision: n.Revision, TypeID: n.TypeID, Version: n.Version, Name: "二楼", Endpoints: before.Endpoints}
	if p, err := s.Preview(actor, rename); err != nil || p.RequiresConfirmation || p.RequiresProof {
		t.Fatal("rename", err)
	}
	if _, err := s.Save(actor, api.SaveNode{Change: rename, Token: "invalid"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ignored ticket", err)
	}
	n = oneInventoryWrite(t, func() (api.Node, error) { return s.Save(actor, api.SaveNode{Change: rename}) })
	g.Name = "一楼灯组"
	g = oneInventoryWrite(t, func() (api.NodeGroup, error) { return s.GroupSave(actor, api.SaveNodeGroup{Group: g}) })
	after, err := s.Detail(actor, api.NodeRef{ID: n.ID})
	if err != nil || n.Name != rename.Name || n.Revision != 2 || g.Revision != 2 || !reflect.DeepEqual(before.Endpoints, after.Endpoints) || !reflect.DeepEqual(before.Schema, after.Schema) {
		t.Fatal("rename changed descriptor", err)
	}
	if _, err := s.Save(actor, create); !errors.Is(err, access.ErrConflict) {
		t.Fatal("retried after rename", err)
	}
	if _, err := s.GroupSave(actor, empty); !errors.Is(err, access.ErrConflict) {
		t.Fatal("retried group after rename", err)
	}
	var writes, issues int
	if err := h.db.Read().QueryRow(`SELECT count(*) FROM audit_records WHERE subject=? AND outcome='ok'
 AND ((target=? AND action IN ('nodes.create','nodes.update')) OR (target=? AND action='nodes.groups.save'))`, member.ID, n.ID, g.ID).Scan(&writes); err != nil || writes != 4 {
		t.Fatal("audit", writes, err)
	}
	if err := h.db.Read().QueryRow(`SELECT count(*) FROM audit_records WHERE subject=? AND outcome='ok'
 AND action IN ('impact.issue','confirmation.issue')`, member.ID).Scan(&issues); err != nil || issues != 0 {
		t.Fatal("issued a ticket", issues, err)
	}
	// Same display names with fresh keys are independent entries.
	create.Change.Name = n.Name
	empty.Group.Name = g.Name
	create.RequestID = "21e01c79-5a55-412c-ae45-a1b010ccfc61"
	empty.RequestID = create.RequestID
	if _, err := s.Save(actor, create); err != nil {
		t.Fatal("next node", err)
	}
	if v, err := s.GroupSave(actor, empty); err != nil || len(v.Members) != 0 {
		t.Fatal("next empty group", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(actor, create); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked creation", err)
	}
	if _, err := s.GroupSave(actor, empty); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked grouping", err)
	}
}

func TestInventoryReferenceReplacementAndIsolation(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	if err := h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	actor := mustLogin(t, h.s, "east", "root", testSecret)
	s := nodeService(h)
	ty := nodeType(t, s, actor, "传感器")
	create := api.SaveNode{RequestID: nodeCreationKey, Change: api.NodeChange{Action: "create", Name: "客厅", TypeID: ty.ID, Version: 1, Endpoints: []api.NodeEndpoint{}}}
	n, err := s.Save(actor, create)
	if err != nil {
		t.Fatal(err)
	}
	rename := api.NodeChange{Action: "update", ID: n.ID, Revision: 1, TypeID: n.TypeID, Version: 1, Name: "办公室", Endpoints: []api.NodeEndpoint{}}
	p, err := s.Preview(actor, rename)
	if err != nil || p.RequiresConfirmation {
		t.Fatal("root rename", err)
	}
	account, err := h.s.Me(actor)
	if err != nil {
		t.Fatal(err)
	}
	link := links.Link{Space: account.Space.ID, Target: n.ID, Owner: "hidden", Kind: "task", ID: "private-source", Revision: 1}
	replace := func() {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Link(ctx, tx, link) }); err != nil {
			t.Fatal(err)
		}
	}
	replace()
	if _, err := s.Save(actor, api.SaveNode{Change: rename}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reference added after preview", err)
	}
	p, err = s.Preview(actor, rename)
	raw, _ := json.Marshal(p)
	if err != nil || !p.Referenced || !p.RequiresConfirmation || strings.Contains(string(raw), link.ID) {
		t.Fatal("reference preview", err)
	}
	ack, err := s.Review(actor, api.NodeReview{Change: rename, Proof: api.Proof{Password: "not checked"}})
	if err != nil {
		t.Fatal(err)
	}
	link.Revision++
	replace()
	if _, err := s.Save(actor, api.SaveNode{Change: rename, Token: ack.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("link changed while still referenced", err)
	}
	ack, err = s.Review(actor, api.NodeReview{Change: rename})
	if err != nil {
		t.Fatal(err)
	}
	g, err := s.GroupSave(actor, api.SaveNodeGroup{RequestID: nodeCreationKey, Group: api.NodeGroup{Name: "测试", Members: []api.NodePlacement{}}})
	if err != nil {
		t.Fatal(err)
	}
	west, err := h.s.CreateSpace(actor, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.s.Switch(actor, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	other := app.WithSession(t.Context(), session)
	if _, err := s.Save(other, api.SaveNode{Change: rename, Token: ack.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign write", err)
	}
	g.Name = "另一名称"
	if _, err := s.GroupSave(other, api.SaveNodeGroup{Group: g}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign group", err)
	}
	create.Change.TypeID = nodeType(t, s, other, "传感器").ID
	if v, err := s.Save(other, create); err != nil || v.ID == n.ID {
		t.Fatal("cross-space creation key", err)
	}
}

func TestInventoryRenameWithoutEndpoints(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, actor, _ := h.operator(t, "editor", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage")
	ty := nodeType(t, s, actor, "灯")
	n, err := s.Save(actor, api.SaveNode{Change: api.NodeChange{
		Action: "create", TypeID: ty.ID, Version: ty.Version, Name: "甲", Endpoints: []api.NodeEndpoint{},
	}})
	if err != nil {
		t.Fatal(err)
	}
	change := api.NodeChange{Action: "update", ID: n.ID, Revision: n.Revision, TypeID: n.TypeID, Version: n.Version}
	for _, name := range []string{"乙", "丙"} {
		change.Name = name
		if p, err := s.Preview(actor, change); err != nil || p.RequiresConfirmation || p.RequiresProof {
			t.Fatal("unexpected rename confirmation", err)
		}
		if _, err := s.Save(actor, api.SaveNode{Change: change}); err != nil {
			t.Fatal("direct rename", err)
		}
		d, err := s.Detail(actor, api.NodeRef{ID: n.ID})
		if err != nil || d.Name != name || d.Revision != change.Revision+1 || d.Endpoints == nil || len(d.Endpoints) != 0 {
			t.Fatal("empty descriptor changed", err)
		}
		change.Revision, change.Endpoints = d.Revision, d.Endpoints
	}

	wired := addNode(t, s, actor, ty, "有端点")
	change.ID, change.Revision, change.Endpoints = wired.ID, wired.Revision, nil
	if _, err := s.Save(actor, api.SaveNode{Change: change}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("omission would silently remove endpoints", err)
	}
	change.Endpoints = []api.NodeEndpoint{}
	if p, err := s.Preview(actor, change); err != nil || !p.RequiresConfirmation {
		t.Fatal("clearing endpoints requires confirmation", err)
	}
	if _, err := s.Save(actor, api.SaveNode{Change: change}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cleared endpoints without confirmation", err)
	}
	d, err := s.Detail(actor, api.NodeRef{ID: wired.ID})
	if err != nil || d.Revision != wired.Revision || len(d.Endpoints) != 2 {
		t.Fatal("lost endpoints", err)
	}
	// Changing only the bound capabilities also changes the endpoint.
	change.Name, change.Endpoints = wired.Name, d.Endpoints
	change.Endpoints[0].Capabilities = []string{"property.temperature"}
	if _, err := s.Save(actor, api.SaveNode{Change: change}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("rebound capabilities without confirmation", err)
	}
}

func TestInventoryFrozenTargetsIgnoreStalePeers(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, actor, _ := h.operator(t, "planner", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "nodes.groups")
	ty := nodeType(t, s, actor, "灯")
	newLamp := func(name string) api.Node {
		t.Helper()
		n, err := s.Save(actor, api.SaveNode{Change: api.NodeChange{
			Action: "create", TypeID: ty.ID, Version: ty.Version, Name: name, Endpoints: []api.NodeEndpoint{},
		}})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	target := newLamp("共用灯")
	peers := []api.Node{newLamp("东灯"), newLamp("西灯")}
	for _, peer := range peers {
		g := saveGroup(t, s, actor, api.NodeGroup{Name: peer.Name + "组", Members: []api.NodePlacement{
			{ID: target.ID, Revision: target.Revision}, {ID: peer.ID, Revision: peer.Revision},
		}})
		if _, err := s.Freeze(actor, g); err != nil {
			t.Fatal(err)
		}
	}
	rename := func(n api.Node) api.NodeChange {
		return api.NodeChange{Action: "update", ID: n.ID, Revision: n.Revision, Name: n.Name + "改名",
			TypeID: n.TypeID, Version: n.Version, Endpoints: []api.NodeEndpoint{}}
	}
	review := func(n api.Node) api.SaveNode {
		t.Helper()
		c := rename(n)
		ticket, err := s.Review(actor, api.NodeReview{Change: c})
		if err != nil {
			t.Fatal(err)
		}
		return api.SaveNode{Change: c, Token: ticket.Token}
	}
	pending := review(target)
	for i, peer := range peers {
		// Only a peer's node revision changes. The group and the shared
		// target retain their revisions, but this group's snapshot is stale.
		if _, err := s.Save(actor, review(peer)); err != nil {
			t.Fatal(err)
		}
		p, err := s.Preview(actor, rename(target))
		live := i == 0
		if err != nil || !p.Referenced || p.Frozen != live || p.RequiresConfirmation != live {
			t.Fatal("remaining live snapshots", i, p.Frozen, p.RequiresConfirmation, err)
		}
		if live {
			if _, err := s.Save(actor, pending); !errors.Is(err, access.ErrConflict) {
				t.Fatal("changed frozen set with unchanged visible risk", err)
			}
		}
	}
	if _, err := s.Save(actor, api.SaveNode{Change: rename(target)}); err != nil {
		t.Fatal("stale peers blocked a direct rename", err)
	}
}
