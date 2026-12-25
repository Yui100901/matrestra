package host

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestCatalogDocumentVersionsAndGrants(t *testing.T) {
	h := featureFixture(t, catalog.Bundle)
	author, editor, _ := h.operator(t, "author", "catalog.read", "catalog.docs", "catalog.docs_edit", "catalog.export")
	m, reader := h.account(t, "visitor")
	account, err := h.s.Me(editor)
	if err != nil {
		t.Fatal(err)
	}
	s := index.Service{Runtime: h.runtime()}
	src, dst := resource("lamp", "东厅灯"), resource("rack", "机架乙")
	put := func(space string, r api.Resource) error {
		return h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return index.Index(ctx, tx, space, r) })
	}
	for _, r := range []api.Resource{src, dst} {
		if err := put(account.Space.ID, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := put("elsewhere", resource("foreign", "其他空间")); err != nil {
		t.Fatal(err)
	}
	role := h.create(t, "查看资料", "catalog.read", "catalog.docs")
	srcBinding := h.bind(t, m, role, src.Scope)
	change := api.ResourceDocumentSave{ResourceDocumentRef: api.ResourceDocumentRef{Resource: src.ID}, Revision: 1, Title: "接线图", Note: "复核线路", Change: "初稿", File: "接线说明.md", Content: base64.StdEncoding.EncodeToString([]byte("接线第一版"))}
	if _, err := s.SaveDocument(reader, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only", err)
	}
	wrong := change
	wrong.Resource = "foreign"
	if _, err := s.SaveDocument(editor, wrong); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other space", err)
	}
	wrong = change
	wrong.Revision++
	if _, err := s.SaveDocument(editor, wrong); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale resource", err)
	}
	v1, err := s.SaveDocument(editor, change)
	if err != nil || v1.Version != 1 || v1.MemberID != author.ID || v1.At == 0 || v1.Size != len("接线第一版") {
		t.Fatal(v1, err)
	}
	result, err := s.Search(reader, api.CatalogQuery{})
	if err != nil || !slices.Equal(result.DocumentTargets, []string{src.ID}) {
		t.Fatal("no schema required", result, err)
	}
	exported, err := s.Export(editor, api.CatalogQuery{})
	body, _ := json.Marshal(exported)
	if err != nil || len(exported.DocumentTargets) != 0 || strings.Contains(string(body), "接线") || strings.Contains(string(body), change.Content) {
		t.Fatal("export leak", err)
	}
	pin := api.ResourcePinChange{ResourceDocumentRef: v1.ResourceDocumentRef, Destination: dst.ID, Revision: 1}
	if err := s.Pin(reader, pin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("viewer linked", err)
	}
	if err := s.Pin(editor, pin); err != nil {
		t.Fatal(err)
	}
	if err := s.Pin(editor, pin); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	for _, r := range []api.Resource{src, dst} {
		r.Retired = true
		r.Revision++
		if err := put(account.Space.ID, r); !errors.Is(err, access.ErrConflict) {
			t.Fatal("retired with pointer", err)
		}
	}
	next := change
	next.ResourceDocumentRef = v1.ResourceDocumentRef
	next.Change = "更新附件"
	next.Content = base64.StdEncoding.EncodeToString([]byte("接线第二版"))
	v2, err := s.SaveDocument(editor, next)
	if err != nil || v2.Version != 2 {
		t.Fatal(v2, err)
	}
	if _, err := s.SaveDocument(editor, next); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale", err)
	}
	next.File = ""
	next.Content = ""
	next.Change = "补充说明"
	next.Note = "注意颜色"
	next.Version = 2
	v3, err := s.SaveDocument(editor, next)
	if err != nil || v3.File != v1.File || v3.Version != 3 {
		t.Fatal(v3, err)
	}
	if err := s.ArchiveDocument(editor, v3.ResourceDocumentRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("pinned earlier version", err)
	}
	target := api.ResourceDocumentQuery{Resource: dst.ID}
	docs, err := s.Documents(editor, target)
	if err != nil || len(docs.Pins) != 1 || docs.Pins[0].Document == nil || *docs.Pins[0].Document != v1 || docs.Pins[0].Latest == nil || *docs.Pins[0].Latest != v3 || !docs.Editable {
		t.Fatal(docs, err)
	}
	q := api.ResourceFileQuery{ResourceDocumentRef: v1.ResourceDocumentRef, Pin: docs.Pins[0].ID}
	if _, err := s.Download(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing destination grant", err)
	}
	h.bind(t, m, role, dst.Scope)
	file, err := s.Download(reader, q)
	if err != nil || file.Content != change.Content {
		t.Fatal("download pinned", err)
	}
	different := q
	different.Version = 2
	if _, err := s.Download(reader, different); !errors.Is(err, access.ErrDenied) {
		t.Fatal("wrong version", err)
	}
	swap := api.ResourceRepin{ResourcePinChange: pin, Pin: q.Pin, Next: v3.Version}
	if err := s.Repin(reader, swap); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only", err)
	}
	stale := swap
	stale.Next = v2.Version
	if err := s.Repin(editor, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("source advanced", err)
	}
	stale = swap
	stale.Revision++
	if err := s.Repin(editor, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("destination advanced", err)
	}
	dup := pin
	dup.Version = v3.Version
	if err := s.Pin(editor, dup); err != nil {
		t.Fatal(err)
	}
	if err := s.Repin(editor, swap); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	docs, err = s.Documents(reader, target)
	if err != nil || len(docs.Pins) != 2 {
		t.Fatal(docs, err)
	}
	for _, p := range docs.Pins {
		if p.Document.Version == v3.Version {
			if err := s.Unpin(editor, api.ResourceUnpin{ID: p.ID, Destination: dst.ID, Revision: 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Repin(editor, swap); err != nil {
		t.Fatal(err)
	}
	if err := s.Repin(editor, swap); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale retry", err)
	}
	if err := s.Unpin(editor, api.ResourceUnpin{ID: q.Pin, Destination: dst.ID, Revision: 1}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale unpin", err)
	}
	if _, err := s.Download(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old pointer", err)
	}
	if original, err := s.Download(reader, api.ResourceFileQuery{ResourceDocumentRef: v1.ResourceDocumentRef}); err != nil || original.Content != change.Content {
		t.Fatal("lost history", err)
	}
	docs, err = s.Documents(reader, target)
	if err != nil || len(docs.Pins) != 1 || docs.Pins[0].Latest != nil || *docs.Pins[0].Document != v3 {
		t.Fatal(docs, err)
	}
	q = api.ResourceFileQuery{ResourceDocumentRef: v3.ResourceDocumentRef, Pin: docs.Pins[0].ID}
	if got, err := s.Download(reader, q); err != nil || got.Content != base64.StdEncoding.EncodeToString([]byte("接线第二版")) {
		t.Fatal("replacement", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(srcBinding)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Download(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked source", err)
	}
	if _, err := s.Download(reader, api.ResourceFileQuery{ResourceDocumentRef: v1.ResourceDocumentRef}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("direct revoked", err)
	}
	docs, err = s.Documents(reader, target)
	if err != nil || len(docs.Pins) != 0 || docs.Editable {
		t.Fatal("source leaked", docs, err)
	}
	h.bind(t, m, h.create(t, "管理目标", "catalog.read", "catalog.docs", "catalog.docs_edit"), dst.Scope)
	docs, err = s.Documents(reader, target)
	if err != nil || len(docs.Pins) != 1 || docs.Pins[0].Document != nil || docs.Pins[0].Latest != nil || docs.Pins[0].From != "" {
		t.Fatal("pointer leak", docs, err)
	}
	if err := s.Pin(reader, pin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing source", err)
	}
	if err := s.Repin(reader, swap); !errors.Is(err, access.ErrDenied) {
		t.Fatal("source revoked", err)
	}
	if err := s.Unpin(reader, api.ResourceUnpin{ID: q.Pin, Destination: dst.ID, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Download(editor, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("removed pointer", err)
	}
	if err := s.ArchiveDocument(editor, v2.ResourceDocumentRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("archived stale", err)
	}
	if err := s.ArchiveDocument(editor, v3.ResourceDocumentRef); err != nil {
		t.Fatal(err)
	}
	if err := s.Pin(editor, pin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("linked archived", err)
	}
	docs, err = s.Documents(editor, api.ResourceDocumentQuery{Resource: src.ID})
	if err != nil || len(docs.Versions) != 3 || !docs.Versions[2].Archived || docs.Versions[0].Version != 3 {
		t.Fatal(docs, err)
	}
	file, err = s.Download(editor, api.ResourceFileQuery{ResourceDocumentRef: v3.ResourceDocumentRef})
	if err != nil || file.Content != base64.StdEncoding.EncodeToString([]byte("接线第二版")) {
		t.Fatal("retained attachment", err)
	}
	change.File = ""
	change.Content = ""
	if _, err := s.SaveDocument(editor, change); err != nil {
		t.Fatal("note only", err)
	}
	dst.Retired = true
	dst.Revision++
	if err := put(account.Space.ID, dst); err != nil {
		t.Fatal("still referenced", err)
	}
}
