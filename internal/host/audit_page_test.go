package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
)

func TestAuditPageFiltersAndCursor(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "history")
	if _, err := h.s.SearchAudit(ctx, api.AuditQuery{}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("audit must require a grant", err)
	}
	binding := h.bind(t, m, h.builtin(t, "audit_viewer"), domain.Whole)
	me, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	insert := func(from, to int) {
		t.Helper()
		err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			for n := from; n <= to; n++ {
				space := me.Space.ID
				if n == 0 {
					space = "other-space"
				}
				_, err := tx.ExecContext(ctx, `INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
					VALUES(?,?,?,?,?,?,?,?,?)`, fmt.Sprintf("row-%03d", n), space, "internal-principal", "worker",
					fmt.Sprintf("asset-%03d", n), "internal-cause", "custom.test", "ok", 1700000000000)
				if err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	insert(0, 205)
	q := api.AuditQuery{Field: "action", Query: "CUSTOM.test", Start: 1700000000000, End: 1700000000001, Outcome: "ok"}
	expect := 205
	for page := 0; page < 3; page++ {
		result, err := h.s.SearchAudit(ctx, q)
		if err != nil || len(result.Items) != min(100, expect) || (result.Next != "") != (page < 2) {
			t.Fatal("bad page", page, len(result.Items), err)
		}
		for _, row := range result.Items {
			if row.Target != fmt.Sprintf("asset-%03d", expect) {
				t.Fatal("repeated or missing target", expect, row.Target)
			}
			expect--
		}
		if page == 0 {
			insert(206, 208)
		}
		q.Before = result.Next
	}
	for _, filter := range []api.AuditQuery{
		{Before: "row-000"}, {Before: "does-not-exist"}, {Field: "subject", Query: "asset-001"},
		{Field: "target", Query: "asset_001"}, {Query: "custom.test", End: 1700000000000},
		{Query: "custom.test", Outcome: "denied"}, {Query: "internal-principal"}, {Query: "internal-cause"},
	} {
		result, err := h.s.SearchAudit(ctx, filter)
		if err != nil || len(result.Items) > 0 || result.Next != "" {
			t.Fatal("escaped scope or filter", filter, err)
		}
	}
	for _, filter := range []api.AuditQuery{{Field: "actor"}, {Outcome: "wrong"}, {Start: 2, End: 2}, {Start: -1}} {
		if _, err := h.s.SearchAudit(ctx, filter); !errors.Is(err, app.ErrInvalid) {
			t.Fatal("bad filter accepted", filter, err)
		}
	}
	c := h.server(t)
	_, key := c.send("/api/v1/login", api.Login{Space: "east", Handle: m.Handle, Password: testSecret + "-rotated"}, "", 200)
	raw, _ := c.send("/api/v1/iam/audit/search", api.AuditQuery{Field: "target", Query: "asset-001"}, key, 200)
	var view api.AuditPage
	if json.Unmarshal(raw, &view) != nil || len(view.Items) != 1 || view.Items[0].Subject != "worker" || bytes.Contains(raw, []byte("internal-")) {
		t.Fatal("wrong HTTP projection")
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if v, err := h.s.SearchAudit(ctx, api.AuditQuery{Before: "row-105"}); !errors.Is(err, app.ErrDenied) || len(v.Items) > 0 {
		t.Fatal("continued reading after revocation", err)
	}
}

func TestAuditBusinessReferences(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "history")
	h.bind(t, m, h.builtin(t, "audit_viewer"), domain.Whole)
	me, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for _, tc := range []struct {
			space, cause, action string
			count                int
		}{
			{me.Space.ID, "group-id", "batches.accept", 15}, {me.Space.ID, "single-id", "actions.accept", 5},
			{me.Space.ID, "group-id-2", "batches.accept", 101}, {"elsewhere", "single-id", "actions.accept", 1},
			{"elsewhere", "session-id", "actions.accept", 1}, {me.Space.ID, "session-id", "clients.logout", 1},
		} {
			for i := range tc.count {
				action := tc.action
				if i > 0 {
					action = "job.done"
				}
				_, err := tx.ExecContext(ctx, `INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
     VALUES(?,?,'internal','member','node',?,?,'ok',?)`, fmt.Sprintf("%s-%s-%03d", tc.space, tc.cause, i), tc.space, tc.cause, action, i+10)
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for cause, n := range map[string]int{"group-id": 15, "single-id": 5, "group-id-2": 101, "session-id": 0, "group-": 0, "GROUP-ID": 0} {
		q := api.AuditQuery{Field: "cause", Query: cause}
		total := 0
		for {
			page, err := h.s.SearchAudit(ctx, q)
			if err != nil || len(page.Items) != min(n-total, 100) {
				t.Fatal(cause, total, len(page.Items), err)
			}
			for _, v := range page.Items {
				if v.Cause != cause || v.At != int64(total+10) {
					t.Fatal("unexpected trace order or leak", total, v)
				}
				total++
			}
			if page.Next == "" {
				break
			}
			if total >= n {
				t.Fatal("unexpected extra page")
			}
			q.Before = page.Next
		}
		if total != n {
			t.Fatal(total, n)
		}
		if page, err := h.s.SearchAudit(ctx, api.AuditQuery{Query: cause}); err != nil || len(page.Items) != min(n, 100) {
			t.Fatal(cause, len(page.Items), err)
		}
	}
	if _, err := h.s.SearchAudit(ctx, api.AuditQuery{Field: "cause", Query: " "}); !errors.Is(err, app.ErrInvalid) {
		t.Fatal(err)
	}
}
