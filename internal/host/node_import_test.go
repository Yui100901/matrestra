package host

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func nodeSheet(body string) api.NodeTable {
	return api.NodeTable{Source: "东区盘点", Format: "csv", Content: base64.StdEncoding.EncodeToString([]byte("外部编号,节点标识,当前修订,节点名称,类型标识,类型版本\n" + body))}
}

func TestNodeTableHundredRowsAndReplay(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, editor, _ := h.operator(t, "keeper", "nodes.read", "nodes.manage", "nodes.types", "nodes.define", "nodes.create", "nodes.import", "catalog.read", "catalog.export")
	ty := nodeType(t, s, editor, "设备类型")
	var body strings.Builder
	var existing []api.Node
	for i := range 60 {
		fmt.Fprintf(&body, "X-%d,,,新增%02d,%s,1\n", i, i, ty.ID)
	}
	for i := range 35 {
		v := addNode(t, s, editor, ty, fmt.Sprintf("原名%02d", i))
		existing = append(existing, v)
		name := v.Name
		if i < 25 {
			name = fmt.Sprintf("改名%02d", i)
		}
		fmt.Fprintf(&body, ",%s,1,%s,%s,1\n", v.ID, name, v.TypeID)
	}
	body.WriteString("A,,,=1+1,T1,1\nB,,,,T1,1\nC,,,类型缺失,unknown,1\nD,,,版本无效,T1,-1\n,unknown,1,找不到,,\n")
	table := nodeSheet(body.String())
	snapshot, err := s.Detail(editor, api.NodeRef{ID: existing[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	check := func(expected map[string]int) api.NodeSelection {
		t.Helper()
		selection := api.NodeSelection{Table: table}
		rows, err := s.PreviewTable(editor, table)
		if err != nil || len(rows) != 100 {
			t.Fatal(len(rows), err)
		}
		counts := map[string]int{}
		for i, r := range rows {
			if r.Line != i+2 {
				t.Fatal("line", r)
			}
			counts[r.Action]++
			if r.Action == "create" || r.Action == "update" {
				selection.Lines = append(selection.Lines, r.Line)
			}
			if r.Action == "error" && (r.Column == "" || r.Problem == "" || r.Prior != "" || r.ID != "") {
				t.Fatal("bad error projection", r)
			}
		}
		if !reflect.DeepEqual(counts, expected) {
			t.Fatal(counts)
		}
		raw, _ := json.Marshal(rows)
		if strings.Contains(string(raw), "node.test") || strings.Contains(string(raw), "=1+1") {
			t.Fatal("endpoint or formula reflected")
		}
		return selection
	}
	selection := check(map[string]int{"create": 60, "update": 25, "skip": 10, "error": 5})
	if len(selection.Lines) != 85 {
		t.Fatal("selection", len(selection.Lines))
	}
	if list, err := s.List(editor); err != nil || len(list) != 35 {
		t.Fatal("preview wrote nodes", err)
	}
	bad := selection
	bad.Lines = []int{2, 101}
	if _, err := s.ReviewTable(editor, api.NodeImportReview{Selection: bad, Proof: operatorProof()}); err == nil {
		t.Fatal("selected invalid row")
	}
	if _, err := s.ApplyTable(editor, api.NodeImportApply{Selection: selection}); err == nil {
		t.Fatal("missing proof")
	}
	review, err := s.ReviewTable(editor, api.NodeImportReview{Selection: selection, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	apply := api.NodeImportApply{Selection: selection, Token: review.Token}
	result, err := s.ApplyTable(editor, apply)
	if err != nil || len(result.Rows) != 85 {
		t.Fatal("apply", len(result.Rows), err)
	}
	if _, err := s.ApplyTable(editor, apply); err == nil {
		t.Fatal("replayed")
	}
	check(map[string]int{"skip": 95, "error": 5})
	if list, err := s.List(editor); err != nil || len(list) != 95 {
		t.Fatal("wrong total", len(list), err)
	}
	live, err := s.Detail(editor, api.NodeRef{ID: snapshot.ID})
	if err != nil || live.Name != "改名00" || live.Revision != 2 || !reflect.DeepEqual(live.Endpoints, snapshot.Endpoints) || !reflect.DeepEqual(live.Schema, snapshot.Schema) {
		t.Fatal("rename changed descriptor", err)
	}
	history, err := s.TableHistory(editor)
	if err != nil || len(history) != 1 || history[0].Source != table.Source || len(history[0].Rows) != 85 {
		t.Fatal("receipt", err)
	}
	var audits int
	if err = h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE cause=? AND action IN ('nodes.import_create','nodes.import_update')", result.ID).Scan(&audits); err != nil || audits != 85 {
		t.Fatal(audits, err)
	}
	t.Log("100 previewed: 60 new, 25 renamed, 10 unchanged, 5 invalid; 85 applied once")
}

func TestNodeImportAuthorizationAndConcurrentEdit(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, admin, _ := h.operator(t, "planner", "nodes.types", "nodes.create", "nodes.read", "nodes.manage", "nodes.define", "nodes.import")
	ty := nodeType(t, s, admin, "测试")
	a, b := addNode(t, s, admin, ty, "A"), addNode(t, s, admin, ty, "B")
	m, user, _ := h.operator(t, "partial", "nodes.types", "nodes.import")
	binding := h.bind(t, m, h.create(t, "单台维护", "nodes.read", "nodes.manage", "catalog.read", "catalog.export"), contract.Scope(a))
	table := nodeSheet(fmt.Sprintf(",%s,1,本地,,\n,%s,1,外部,,\nNEW,,,设备,%s,1\n", a.ID, b.ID, ty.ID))
	preview, err := s.PreviewTable(user, table)
	if err != nil || len(preview) != 3 || preview[0].Action != "update" || preview[1].Action != "error" || preview[1].Prior != "" || preview[2].Action != "error" {
		t.Fatal(preview, err)
	}
	exported, err := s.ExportTable(user, api.NodeTableExport{IDs: []string{a.ID, b.ID}})
	if err != nil || len(exported) != 1 || exported[0] != a {
		t.Fatal(exported, err)
	}
	selection := api.NodeSelection{Table: table, Lines: []int{2}}
	proof, err := s.ReviewTable(user, api.NodeImportReview{Selection: selection, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	adminChoice := api.NodeSelection{Table: nodeSheet(fmt.Sprintf(",%s,1,更新后,,\n", a.ID)), Lines: []int{2}}
	ticket, err := s.ReviewTable(admin, api.NodeImportReview{Selection: adminChoice, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyTable(admin, api.NodeImportApply{Selection: adminChoice, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyTable(user, api.NodeImportApply{Selection: selection, Token: proof.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale", err)
	}
	if detail, err := s.Detail(user, api.NodeRef{ID: a.ID}); err != nil || detail.Name != "更新后" {
		t.Fatal("overwritten", err)
	}
	if other, err := s.TableHistory(user); err != nil || len(other) != 0 {
		t.Fatal("foreign import", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.ExportTable(user, api.NodeTableExport{IDs: []string{a.ID}}); !errors.Is(err, access.ErrDenied) || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
