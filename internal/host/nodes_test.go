package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	links "github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func nodeService(h *roleLab) *inventory.Service {
	return &inventory.Service{Runtime: h.runtime(), Index: inventory.Index{Put: index.Index, ReferencedBy: index.ReferencedBy, ReferenceDigest: index.ReferenceDigest}}
}

func sampleType(name string) api.NodeType {
	return api.NodeType{Name: name, Kind: "device", Schema: api.NodeSchema{
		Properties: []api.FieldSpec{{Key: "temperature", Type: "number", Unit: "℃"}},
		Events:     []api.EventSpec{{Key: "alert", Fields: []api.FieldSpec{{Key: "hot", Type: "boolean"}}}},
		Actions:    []api.ActionSpec{{Key: "reset", Risk: "high", Access: "free", Inputs: []api.FieldSpec{}, Outputs: []api.FieldSpec{}}},
	}}
}
func nodeType(t *testing.T, s *inventory.Service, ctx context.Context, name string) api.NodeType {
	t.Helper()
	out, err := s.Publish(ctx, api.PublishNodeType{Definition: sampleType(name)})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func addNode(t *testing.T, s *inventory.Service, ctx context.Context, ty api.NodeType, name string) api.Node {
	t.Helper()
	v, err := s.Save(ctx, api.SaveNode{Change: api.NodeChange{
		Action: "create", Name: name, TypeID: ty.ID, Version: ty.Version,
		Endpoints: []api.NodeEndpoint{
			{Label: "主连接", Transport: "https", Host: "node.test", Port: 443, Capabilities: []string{"property.temperature", "action.reset"}},
			{Label: "备用", Transport: "mqtts", Host: "2001:db8::1", Port: 8883, Capabilities: []string{"event.alert"}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestInventoryVersionPinningAndStableTargets(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, writer, _ := h.operator(t, "designer", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "catalog.read")
	viewer, reader := h.account(t, "reader")
	v1 := nodeType(t, s, writer, "温控")
	v := addNode(t, s, writer, v1, "设备")
	hidden := addNode(t, s, writer, v1, "另一个设备")
	role := h.create(t, "只读目录", "catalog.read")
	h.bind(t, viewer, role, contract.Scope(v))
	checkCatalogName := func(want string) {
		t.Helper()
		result, err := h.s.Capabilities(reader)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range result.Objects {
			if item.Module == "catalog" && item.ID == v.ID {
				if item.Name != want {
					t.Fatalf("catalog label got %q, want %q", item.Name, want)
				}
				return
			}
		}
		t.Fatal("missing authorized catalog entry")
	}
	// A catalog projection must never disclose the name on its own.
	checkCatalogName("")
	h.bind(t, viewer, h.create(t, "读取节点", "nodes.read"), contract.Scope(v))
	checkCatalogName(v.Name)
	if items, err := s.List(reader); err != nil || len(items) != 1 || items[0] != v {
		t.Fatal(items, err)
	}
	if detail, err := s.Detail(reader, api.NodeRef{ID: hidden.ID}); !errors.Is(err, access.ErrDenied) || detail.ID != "" {
		t.Fatal("ungranted node", err)
	}
	detail, err := s.Detail(reader, api.NodeRef{ID: v.ID})
	if err != nil || len(detail.Endpoints) != 2 || detail.Endpoints[0].ID == detail.Endpoints[1].ID {
		t.Fatal("multi-endpoint", err)
	}
	// Previous releases are immutable. A tightening is reviewed explicitly.
	next := sampleType(v1.Name)
	next.ID, next.Version = v1.ID, 1
	next.Schema.Actions[0].Access = "licensed"
	next.Schema.Actions[0].Inputs = []api.FieldSpec{{Key: "confirm", Type: "boolean", Required: true}}
	impact, err := s.Compare(writer, next)
	if err != nil || len(impact.Breaking) != 2 || impact.NextVersion != 2 {
		t.Fatal("compatibility", impact, err)
	}
	if _, err := s.Publish(writer, api.PublishNodeType{Definition: next}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("unreviewed", err)
	}
	v2, err := s.Publish(writer, api.PublishNodeType{Definition: next, Reviewed: impact.Breaking})
	if err != nil || v2.ID != v1.ID || v2.Version != 2 {
		t.Fatal("publish", err)
	}
	if _, err := s.Publish(writer, api.PublishNodeType{Definition: next, Reviewed: impact.Breaking}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale publish", err)
	}
	historical, err := s.Version(writer, api.TypeRef{ID: v1.ID, Version: 1})
	if err != nil || historical.Schema.Actions[0].Access != "free" {
		t.Fatal("history changed", err)
	}
	if old, err := s.Detail(reader, api.NodeRef{ID: v.ID}); err != nil || old.Version != 1 {
		t.Fatal("silently upgraded node", err)
	}
	refs := slices.Clone(detail.Endpoints)
	refs[0].Host = "other.test"
	c := api.NodeChange{Action: "update", ID: v.ID, Name: "改名", TypeID: v.TypeID, Version: 2, Revision: v.Revision, Endpoints: refs}
	if _, err := s.Preview(reader, c); !errors.Is(err, access.ErrDenied) {
		t.Fatal("viewer changed node", err)
	}
	preview, err := s.Preview(writer, c)
	if err != nil || !preview.RequiresConfirmation || !preview.RequiresProof || !slices.Equal(preview.Breaking, impact.Breaking) {
		t.Fatal("upgrade diagnostics", err)
	}
	if _, err := s.Save(writer, api.SaveNode{Change: c}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed upgrade", err)
	}
	token, err := s.Review(writer, api.NodeReview{Change: c})
	if err != nil {
		t.Fatal(err)
	}
	// A failed projection must roll back both the new node revision and
	// confirmation consumption, so a retry cannot split the two modules.
	failed := *s
	fault := errors.New("injected projection failure")
	failed.Index.Put = func(context.Context, *sql.Tx, string, api.Resource) error { return fault }
	if _, err := failed.Save(writer, api.SaveNode{Change: c, Token: token.Token}); !errors.Is(err, fault) {
		t.Fatal("projection failure", err)
	}
	if old, err := s.Detail(reader, api.NodeRef{ID: v.ID}); err != nil || old.Revision != 1 || old.Endpoints[0].Host != "node.test" {
		t.Fatal("partial revision", err)
	}
	out, err := s.Save(writer, api.SaveNode{Change: c, Token: token.Token})
	if err != nil || out.ID != v.ID || out.Revision != 2 || out.Name != "改名" {
		t.Fatal(out, err)
	}
	checkCatalogName(out.Name)
	if rows, err := s.History(reader, api.NodeRef{ID: v.ID}); err != nil || len(rows) != 2 || rows[0].Revision != 2 ||
		rows[0].Endpoints != 2 || rows[0].Version != 2 || rows[1].Version != 1 || rows[0].ChangedAt < rows[1].ChangedAt {
		t.Fatal("revision summary", rows, err)
	}
	if rows, err := s.History(reader, api.NodeRef{ID: hidden.ID}); !errors.Is(err, access.ErrDenied) || len(rows) != 0 {
		t.Fatal("ungranted revision summary", err)
	}
	if _, err := s.Save(writer, api.SaveNode{Change: c, Token: token.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale node", err)
	}
	now, err := s.Detail(reader, api.NodeRef{ID: out.ID})
	if err != nil || now.Endpoints[0].ID != detail.Endpoints[0].ID || now.Endpoints[0].Host != "other.test" {
		t.Fatal("stable endpoint", err)
	}
	projection := index.Service{Runtime: h.runtime()}
	page, err := projection.Search(reader, api.CatalogQuery{})
	safe, _ := json.Marshal(page)
	if err != nil || page.Total != 1 || strings.Contains(string(safe), "other.test") || page.Items[0].ID != v.ID || page.Items[0].Name != "改名" {
		t.Fatal("projection", err)
	}
	link := links.Link{Owner: "future", Kind: "task", ID: "task", Revision: 1, Target: v.ID}
	account, err := h.s.Me(writer)
	if err != nil {
		t.Fatal(err)
	}
	link.Space = account.Space.ID
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Link(ctx, tx, link) }); err != nil {
		t.Fatal(err)
	}
	retire := api.NodeChange{Action: "retire", ID: v.ID, Revision: out.Revision}
	if p, err := s.Preview(writer, retire); err != nil || !p.Referenced || !p.CatalogReference || len(p.Groups) != 0 {
		t.Fatal("impact", err)
	}
	if _, err := s.Review(writer, api.NodeReview{Change: retire}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("active reference", err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Unlink(ctx, tx, link) }); err != nil {
		t.Fatal(err)
	}
	token, err = s.Review(writer, api.NodeReview{Change: retire})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(writer, api.SaveNode{Change: retire}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unconfirmed retirement", err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Link(ctx, tx, link) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(writer, api.SaveNode{Change: retire, Token: token.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reference added after review", err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Unlink(ctx, tx, link) }); err != nil {
		t.Fatal(err)
	}
	gone, err := s.Save(writer, api.SaveNode{Change: retire, Token: token.Token})
	if err != nil || !gone.Retired {
		t.Fatal("retire", err)
	}
	checkCatalogName("")
	if _, err := s.Detail(reader, api.NodeRef{ID: v.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("retired detail", err)
	}
	if rows, err := s.History(reader, api.NodeRef{ID: v.ID}); !errors.Is(err, access.ErrDenied) || len(rows) != 0 {
		t.Fatal("retired revision summary", err)
	}
	h.activate(t, "nodes", false)
	if _, err := s.List(writer); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled provider", err)
	}
	page, err = projection.Search(reader, api.CatalogQuery{IncludeRetired: true})
	if err != nil || page.Total != 1 || !page.Items[0].Retired {
		t.Fatal("history after provider disabled", err)
	}
}
