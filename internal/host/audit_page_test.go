package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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
	for _, filter := range []api.AuditQuery{
		{Limit: -1}, {Limit: 101},
		{Field: "actor"}, {Outcome: "wrong"}, {Start: 2, End: 2}, {Start: -1},
		{Field: "combined", Subject: " ", Target: " "}, {Field: "combined", Target: "a\x00b"},
		{Field: "combined", Subject: strings.Repeat("x", 641)}, {Field: "cause", Query: "id", Target: "a"},
		{Subject: "unexpected"}, {Field: "target", Target: "unexpected"},
	} {
		if _, err := h.s.SearchAudit(ctx, filter); !errors.Is(err, app.ErrInvalid) {
			t.Fatal("bad filter accepted", filter, err)
		}
	}
	c := h.server(t)
	_, key := c.send("/api/v1/login", api.Login{Space: "east", Handle: m.Handle, Password: testSecret + "-rotated"}, "", 200)
	// Apply all terms before LIMIT, including on a resumed page. A term is
	// literal, never a wildcard, and must match its own column.
	both := api.AuditQuery{Field: "combined", Subject: " worKER ", Target: "ASSET-", Query: "CuSTom", Outcome: "ok"}
	// Vary the page size across the same cursor chain. Row 000 belongs
	// to another space and the last page has no lookahead.
	paged, remaining := both, 208
	for _, size := range []int{1, 20, 50, 100, 37} {
		paged.Limit = size
		result, err := h.s.SearchAudit(ctx, paged)
		if err != nil || len(result.Items) != size {
			t.Fatal("custom page size", size, len(result.Items), err)
		}
		for _, row := range result.Items {
			if row.Target != fmt.Sprintf("asset-%03d", remaining) {
				t.Fatal("skipped or repeated record", remaining, row.Target)
			}
			remaining--
		}
		if (result.Next == "") != (remaining == 0) {
			t.Fatal("unexpected cursor", remaining)
		}
		paged.Before = result.Next
	}
	first, err := h.s.SearchAudit(ctx, both)
	if err != nil || len(first.Items) != 100 || first.Next == "" || first.Items[0].Target != "asset-208" ||
		!slices.Equal(first.Items[0].Matched, []string{"action", "subject", "target"}) {
		t.Fatal("combined page", len(first.Items), err)
	}
	both.Before = first.Next
	both.Target = "asset-001"
	both.Query = ""
	last, err := h.s.SearchAudit(ctx, both)
	if err != nil || len(last.Items) != 1 || last.Items[0].Target != "asset-001" ||
		!slices.Equal(last.Items[0].Matched, []string{"subject", "target"}) || last.HasTrace {
		t.Fatal("combined cursor", last, err)
	}
	for _, q := range []api.AuditQuery{
		{Field: "combined", Target: "asset-000"}, {Field: "combined", Target: "asset_%"},
		{Field: "combined", Query: "internal-cause", Subject: "worker"}, {Field: "combined", Subject: "internal-principal"},
		{Field: "combined", Target: "asset", Subject: "asset"}, {Field: "combined", Target: "asset", Query: "worker"},
		{Field: "combined", Query: "custom", Subject: "worker", Outcome: "denied"},
	} {
		if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 0 || v.HasTrace {
			t.Fatal("nonmatching criteria", q, err)
		}
	}
	raw, _ := c.send("/api/v1/iam/audit/search", both, key, 200)
	if bytes.Contains(raw, []byte("internal-")) || !bytes.Contains(raw, []byte("asset-001")) {
		t.Fatal("unexpected combined audit projection")
	}
	raw, _ = c.send("/api/v1/iam/audit/search", api.AuditQuery{Field: "target", Query: "asset-001"}, key, 200)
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
			// A node-level event and a marker without the matching business
			// target cannot make a private correlation searchable.
			{me.Space.ID, "private-flow", "ops.diagnostic.agent.success", 1},
			{me.Space.ID, "unconfirmed-flow", "ops.diagnostic.accept", 1},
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
	for cause, n := range map[string]int{"group-id": 15, "single-id": 5, "group-id-2": 101, "session-id": 0, "private-flow": 0, "unconfirmed-flow": 0, "group-": 0, "GROUP-ID": 0} {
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

func TestAuditMatchSources(t *testing.T) {
	h := rolesFixture(t)
	m, ctx := h.account(t, "reader")
	binding := h.bind(t, m, h.builtin(t, "audit_viewer"), domain.Whole)
	me, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const op = "light-001"
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		insert := func(id, space, subject, target, cause, action string, at int) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
 VALUES(?,?,'internal',?,?,?,?,'ok',?)`, id, space, subject, target, cause, action, at)
			return err
		}
		for i, action := range []string{"actions.accept", "job.start", "actions.sent", "actions.result.ok", "job.done"} {
			if err := insert(fmt.Sprintf("event-%d", i), me.Space.ID, "member", "lamp", op, action, i+1); err != nil {
				return err
			}
		}
		// Both extra rows have a private trace, even though another space
		// has an accept receipt with that identifier.
		if err := insert("foreign", "elsewhere", "member", "lamp", "private-trace", "actions.accept", 1); err != nil {
			return err
		}
		for i := range 2 {
			if err := insert(fmt.Sprintf("extra-%d", i), me.Space.ID, "member", op, "private-trace", "identity.exchange", i+6); err != nil {
				return err
			}
		}
		// One event matches all four fields. Newer target-only rows fill
		// the first page without the receipt appearing in it.
		if err := insert("all-fields", me.Space.ID, "accept", "accept", "accept", "actions.accept", 8); err != nil {
			return err
		}
		for i := range 100 {
			if err := insert(fmt.Sprintf("new-%d", i), me.Space.ID, "member", "accept", "private-trace", "job.start", 10+i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	check := func(q api.AuditQuery, count int, trace bool) api.AuditPage {
		t.Helper()
		page, err := h.s.SearchAudit(ctx, q)
		if err != nil || len(page.Items) != count || page.HasTrace != trace {
			t.Fatal(q, len(page.Items), page.HasTrace, err)
		}
		return page
	}
	page := check(api.AuditQuery{Query: "  " + op + " "}, 7, true)
	for i, event := range page.Items {
		want, cause := "cause", op
		if i < 2 {
			want, cause = "target", ""
		}
		if !slices.Equal(event.Matched, []string{want}) || event.Cause != cause || event.At != int64(7-i) {
			t.Fatal(i, event)
		}
	}
	exact := check(api.AuditQuery{Query: op, Field: "cause"}, 5, false)
	for i, event := range exact.Items {
		if event.At != int64(i+1) || event.Cause != op || len(event.Matched) != 0 {
			t.Fatal(i, event)
		}
	}
	check(api.AuditQuery{Query: op, Category: "devices"}, 2, true)
	check(api.AuditQuery{Query: "LIGHT-001"}, 2, false)
	check(api.AuditQuery{Query: "private-trace"}, 0, false)
	check(api.AuditQuery{Query: "a name"}, 0, false)
	page = check(api.AuditQuery{Query: "accept", Start: 8}, 100, true)
	if page.Next == "" || !slices.Equal(page.Items[0].Matched, []string{"target"}) {
		t.Fatal("shortcut should also be available on a page of target hits")
	}
	next := api.AuditQuery{Query: "accept", Start: 8, Before: page.Next}
	tail := check(next, 1, true)
	if tail.Next != "" || !slices.Equal(tail.Items[0].Matched, []string{"action", "subject", "target", "cause"}) {
		t.Fatal(tail)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if page, err := h.s.SearchAudit(ctx, next); !errors.Is(err, app.ErrDenied) || page.HasTrace || len(page.Items) > 0 {
		t.Fatal("revoked reader received search information", page, err)
	}
}

func TestAuditDirectoryAndCategories(t *testing.T) {
	h := rolesFixture(t)
	auditor, ctx := h.account(t, "history")
	h.bind(t, auditor, h.builtin(t, "audit_viewer"), domain.Whole)
	one, _ := h.account(t, "worker1")
	two, _ := h.account(t, "worker2")
	me, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE memberships SET display_name='值班员' WHERE id IN (?,?)", one.ID, two.ID); err != nil {
			return err
		}
		for i := range 107 {
			subject, op := "equipment", "identity.exchange"
			switch i {
			case 0:
				subject, op = one.ID, "batches.accept"
			case 1:
				subject, op = two.ID, "batches.finished.success"
			case 2:
				op = "identity.device.renew"
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
    VALUES(?,?,'internal',?,'target','case1',?,'ok',?)`, fmt.Sprintf("log%d", i), me.Space.ID, subject, op, 10+i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	q := api.AuditQuery{Category: "people", Start: 10, End: 200}
	people, err := h.s.SearchAudit(ctx, q)
	if err != nil || len(people.Items) != 2 || people.Items[0].SubjectName != "" {
		t.Fatal(people, err)
	}
	q.Query = "值班员"
	if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 0 {
		t.Fatal(v, err)
	}
	q.Query = "worker1"
	if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 0 {
		t.Fatal("login name without directory grant", v, err)
	}
	combined := api.AuditQuery{Field: "combined", Category: "people", Query: "群控", Subject: "WORKER1", Target: "target", Start: 10, End: 200}
	checkCombined := func(n int) {
		t.Helper()
		v, err := h.s.SearchAudit(ctx, combined)
		if err != nil || len(v.Items) != n || n > 0 && (v.Items[0].Subject != one.ID || v.Items[0].Action != "batches.accept") {
			t.Fatal("combined directory filter", n, v, err)
		}
	}
	checkCombined(0)
	binding := h.bind(t, auditor, h.create(t, "成员目录", "iam.members"), domain.Whole)
	checkCombined(1)
	combined.Subject, combined.Target = "target", "WORKER1"
	checkCombined(0)
	combined.Subject, combined.Target = "WORKER1", "target"
	q.Query = "WORKER1"
	if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 1 || v.Items[0].Subject != one.ID || v.Items[0].SubjectName != "值班员" || !slices.Equal(v.Items[0].Matched, []string{"subject"}) {
		t.Fatal("visible login must distinguish identical display names", v, err)
	}
	for _, word := range []string{"值班员", "群组", "群控", "batches."} {
		q.Query = word
		v, err := h.s.SearchAudit(ctx, q)
		if err != nil || len(v.Items) != 2 || v.Items[0].Subject != two.ID || v.Items[1].Subject != one.ID || v.Items[1].SubjectName != "值班员" {
			t.Fatal(word, v, err)
		}
		field := "action"
		if word == "值班员" {
			field = "subject"
		}
		for _, row := range v.Items {
			if !slices.Equal(row.Matched, []string{field}) || v.HasTrace {
				t.Fatal("directory/alias attribution", word, row)
			}
		}
	}
	// A login identifies the same membership after a display name change.
	// Match the current directory only, even for events written before it.
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE memberships SET display_name='worker1 领班' WHERE id=?", one.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	q.Field = "subject"
	for _, word := range []string{"worker1", "领班", one.ID} {
		q.Query = word
		v, err := h.s.SearchAudit(ctx, q)
		if err != nil || len(v.Items) != 1 || v.Items[0].Subject != one.ID || v.Items[0].SubjectName != "worker1 领班" || len(v.Items[0].Matched) != 0 {
			t.Fatal("current handle, name and ID must resolve once", word, v, err)
		}
	}
	q.Query = "值班员"
	if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 1 || v.Items[0].Subject != two.ID {
		t.Fatal("old display name", v, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	q.Query = "值班员"
	if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 0 {
		t.Fatal(v, err)
	}
	checkCombined(0)
	q.Query = "worker1"
	if v, err := h.s.SearchAudit(ctx, q); err != nil || len(v.Items) != 0 {
		t.Fatal("login name after revocation", v, err)
	}
	q = api.AuditQuery{Category: "devices"}
	page, err := h.s.SearchAudit(ctx, q)
	if err != nil || len(page.Items) != 100 || page.Next == "" {
		t.Fatal(page.Next, err)
	}
	q.Before = page.Next
	page, err = h.s.SearchAudit(ctx, q)
	if err != nil || len(page.Items) != 5 || page.Next != "" || page.Items[4].Action != "identity.device.renew" {
		t.Fatal(page, err)
	}
	if _, err := h.s.SearchAudit(ctx, api.AuditQuery{Category: "other"}); !errors.Is(err, app.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestAuditSystemSourcesBeforePaging(t *testing.T) {
	h := rolesFixture(t)
	auditor, ctx := h.account(t, "worklog")
	_, visitor := h.account(t, "visitor")
	h.bind(t, auditor, h.builtin(t, "audit_viewer"), domain.Whole)
	me, err := h.s.Me(ctx)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		insert := func(id, space, subject, action string, at int) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO audit_records(id,space_id,actor,subject,target,cause,action,outcome,at)
 VALUES(?,?,'private-actor',?,?,'private-trace',?,'ok',?)`, id, space, subject, id, action, at)
			return err
		}
		if err := insert("old", me.Space.ID, "events", "job.start", 1); err != nil {
			return err
		}
		if err := insert("app", me.Space.ID, "automated", "job.start", 2); err != nil {
			return err
		}
		if err := insert("foreign", "outside", "events", "job.start", 3); err != nil {
			return err
		}
		// A job submitted for a human stays with the recorded person.
		if err := insert("attributed", me.Space.ID, auditor.ID, "job.start", 4); err != nil {
			return err
		}
		for i := range 110 {
			action := []string{"identity.exchange", "identity.device.renew"}[i%2]
			if err := insert(fmt.Sprintf("pulse-%d", i), me.Space.ID, "device", action, 5+i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	q := api.AuditQuery{Category: "system", Start: 1, End: 115, Limit: 1}
	if _, err := h.s.SearchAudit(visitor, q); !errors.Is(err, app.ErrDenied) {
		t.Fatal("system category must not bypass audit access", err)
	}
	for _, want := range []string{"app", "old"} {
		page, err := h.s.SearchAudit(ctx, q)
		if err != nil || len(page.Items) != 1 || page.Items[0].Target != want || (page.Next == "") != (want == "old") {
			t.Fatal("wrong system page", page, err)
		}
		raw, _ := json.Marshal(page)
		if bytes.Contains(raw, []byte("private-")) {
			t.Fatal("internal actor or cause on system page")
		}
		q.Before = page.Next
	}
	q.Field, q.Query, q.Subject = "combined", "job.start", "events"
	page, err := h.s.SearchAudit(ctx, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].Target != "old" || page.Next != "" {
		t.Fatal("combined system search", page, err)
	}
}
