package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (h *licenseLab) cutover() api.LicenseChange {
	c := h.issueChange(1)
	c.Terms.DurationSeconds = 0
	c.Cutover = &api.LicenseCutover{
		Reference: "LC-DA71105000000001", PreviousState: "active",
		StoppedAt: h.now.Add(-time.Minute).UnixMilli(), OfflineUntil: h.now.UnixMilli(),
		ExpiresAt:          h.now.Add(time.Hour).UnixMilli(),
		RegistrationDenied: true, HeartbeatDenied: true, RenewalDenied: true,
	}
	return c
}

func TestLicenseCutoverDeadline(t *testing.T) {
	h := licenseFixture(t)
	c := h.cutover()
	p, err := h.licensing.Preview(h.seller, c)
	if err != nil || p.CutoverSeconds != 3600 || c.Terms.DurationSeconds != 0 {
		t.Fatal(p, err)
	}
	cmd := h.command(t, h.seller, c)
	h.now = h.now.Add(7525 * time.Millisecond)
	r, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || len(r.Keys) != 1 || c.Terms.DurationSeconds != 0 {
		t.Fatal("cutover", err)
	}
	key := r.Keys[0]
	view := h.seats(t, key.ID, 0)
	v := view.License
	if view.Cutover == nil || *view.Cutover != *c.Cutover || len(view.Bindings) != 0 ||
		v.Terms.DurationSeconds != 3592 || v.ActivatedAt != h.now.UnixMilli() || v.State != "active" ||
		c.Cutover.ExpiresAt-v.ExpiresAt != 475 || len(view.Events) != 1 || view.Events[0].ExpiresAt != v.ExpiresAt {
		t.Fatal(view)
	}
	want := api.LicenseCutoverReceipt{IssuedAt: h.now.UnixMilli(), ExpiresAt: v.ExpiresAt, DurationSeconds: 3592, EarlyMillis: 475}
	if view.CutoverReceipt == nil || *view.CutoverReceipt != want {
		t.Fatalf("first issue not reconciled: %+v", view.CutoverReceipt)
	}
	h.now = h.now.Add(8 * time.Minute)
	user := h.bidder(t, "模拟转入", key)
	if bound := h.license(t, key.ID); bound.ExpiresAt != v.ExpiresAt || bound.ActivatedAt != v.ActivatedAt {
		t.Fatal("binding changed deadline", bound)
	}
	h.occupy(t, user)
	h.seats(t, key.ID, 1)
	stopped := h.alter(t, h.license(t, key.ID), "revoke", 0)
	if _, err := h.heartbeat(t.Context(), user, false); err == nil {
		t.Fatal("revoked license renewed")
	}
	if d := h.seats(t, key.ID, 0); len(d.Bindings) > 0 || stopped.State != "revoked" || d.CutoverReceipt == nil || *d.CutoverReceipt != want {
		t.Fatal(d)
	}
	h.now = time.UnixMilli(c.Cutover.ExpiresAt)
	replay, err := h.licensing.Apply(h.seller, cmd)
	if err != nil || !replay.Repeated || len(replay.Keys) != 0 || len(replay.IDs) != 1 || replay.IDs[0] != key.ID {
		t.Fatal("lost original public receipt", err)
	}
	h.cleanSnapshot(t, r.Keys)
	t.Log("preview 3600s, commit +7525ms -> 3592s, 475ms early, delayed binding +8m unchanged, rollback 0 seats")
}

func TestLicenseCutoverReceiptAfterRenewals(t *testing.T) {
	h := licenseFixture(t)
	ordinary := h.writeLicense(t, h.issueChange(1)).IDs[0]
	if d := h.seats(t, ordinary, 0); d.Cutover != nil || d.CutoverReceipt != nil {
		t.Fatal("ordinary issuance claimed a legacy receipt")
	}
	c := h.cutover()
	id := h.writeLicense(t, c).IDs[0]
	first := h.seats(t, id, 0)
	want := api.LicenseCutoverReceipt{IssuedAt: first.License.IssuedAt, ExpiresAt: c.Cutover.ExpiresAt, DurationSeconds: 3600}
	v := first.License
	for range 100 {
		h.now = h.now.Add(time.Millisecond)
		v = h.alter(t, v, "renew", 1)
	}
	view := h.seats(t, id, 0)
	if len(view.Events) != 100 || view.Events[99].Revision != 2 || view.License.ExpiresAt != want.ExpiresAt+100000 ||
		view.CutoverReceipt == nil || *view.CutoverReceipt != want {
		t.Fatal("lost original receipt outside recent events", view.CutoverReceipt)
	}
	// The oldest event must remain reachable even if records were added
	// between requests. A fresh lookup is required on every page.
	q := api.LicenseHistoryQuery{LicenseRef: api.LicenseRef{ProductID: v.ProductID, ID: id}, Limit: 100}
	_, reader, grant := h.operator(t, "readhistory", "licenses.read")
	current, err := h.licensing.History(reader, q)
	if err != nil || len(current.Events) != 100 || current.Next != 2 || current.Events[0].Revision != 101 {
		t.Fatal("first page", len(current.Events), current.Next, err)
	}
	q.Before = current.Next
	v = h.alter(t, v, "shorten", 200)
	view = h.seats(t, id, 0)
	if v.ExpiresAt >= want.ExpiresAt || view.CutoverReceipt == nil || *view.CutoverReceipt != want {
		t.Fatal("shortening changed the original receipt")
	}
	last, err := h.licensing.History(reader, q)
	if err != nil || last.Next != 0 || len(last.Events) != 1 || last.Events[0].Action != "licenses.issue" || last.Events[0].ExpiresAt != want.ExpiresAt {
		t.Fatal("issue beyond first 100", last, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if denied, err := h.licensing.History(reader, q); !errors.Is(err, access.ErrDenied) || len(denied.Events) != 0 || denied.Next != 0 {
		t.Fatal("continued after revocation", denied, err)
	}
	for _, action := range []string{"renew", "shorten"} {
		filter := q
		filter.Action, filter.Before = action, 0
		result, err := h.licensing.History(h.seller, filter)
		if err != nil || result.Next != 0 || len(result.Events) != map[string]int{"renew": 100, "shorten": 1}[action] {
			t.Fatal(action, len(result.Events), result.Next, err)
		}
		for _, item := range result.Events {
			if item.Action != "licenses."+action {
				t.Fatal("wrong operation in filtered history", item.Action)
			}
		}
	}
	// An incomplete history still presents the old inventory, but never
	// substitutes a later deadline for the unavailable first event.
	for _, stmt := range []string{
		"UPDATE license_events SET duration_seconds='broken' WHERE space_id=? AND license_id=? AND revision=1",
		"UPDATE license_events SET duration_seconds=3600,action='licenses.renew' WHERE space_id=? AND license_id=? AND revision=1",
		"DELETE FROM license_events WHERE space_id=? AND license_id=? AND revision=1",
	} {
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt, h.space, id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		view = h.seats(t, id, 0)
		if view.CutoverReceipt != nil || view.Cutover == nil || *view.Cutover != *c.Cutover || view.License.ExpiresAt != v.ExpiresAt {
			t.Fatal("incomplete issue event was not distinguished")
		}
		if missing, err := h.licensing.History(h.seller, q); err != nil || len(missing.Events) != 0 || missing.Next != 0 {
			t.Fatal("malformed issue leaked through history", missing, err)
		}
	}
}

func TestLicenseCutoverUnreadableFirstEvent(t *testing.T) {
	h := licenseFixture(t)
	c := h.cutover()
	id := h.writeLicense(t, c).IDs[0]
	v := h.alter(t, h.license(t, id), "renew", 30)
	// SQLite can retain a text value in an INTEGER column of a legacy table.
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE license_events SET expires_at='broken' WHERE space_id=? AND license_id=? AND revision=1", h.space, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	view := h.seats(t, id, 0)
	if view.CutoverReceipt != nil || view.Cutover == nil || *view.Cutover != *c.Cutover ||
		view.License.ExpiresAt != v.ExpiresAt || len(view.Events) != 1 || view.Events[0].Revision != 2 {
		t.Fatal("malformed first issue should leave the inventory and renewal visible")
	}
}

func TestLicenseCutoverFence(t *testing.T) {
	h := licenseFixture(t)
	_, other, _ := h.operator(t, "second-issuer", "licenses.read", "licenses.issue")
	_, reader, _ := h.operator(t, "reader", "licenses.read")
	c := h.cutover()
	if _, err := h.licensing.Preview(reader, c); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader", err)
	}
	one := h.command(t, h.seller, c)
	c.RequestID = rand.Text()
	two := h.command(t, other, c)
	var wg sync.WaitGroup
	start := make(chan struct{})
	var results [2]api.LicenseResult
	var failures [2]error
	for i, a := range []context.Context{h.seller, other} {
		wg.Go(func() {
			<-start
			results[i], failures[i] = h.licensing.Apply(a, []api.ApplyLicense{one, two}[i])
		})
	}
	close(start)
	wg.Wait()
	var success, conflict int
	var id string
	for i, err := range failures {
		switch {
		case err == nil && len(results[i].Keys) == 1:
			success++
			id = results[i].IDs[0]
		case errors.Is(err, access.ErrConflict) && len(results[i].Keys) == 0:
			conflict++
		default:
			t.Fatal("unexpected response", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatal(success, conflict)
	}
	v := h.alter(t, h.license(t, id), "revoke", 0)
	v = h.alter(t, v, "archive", 0)
	h.now = h.now.Add(time.Second)
	clean := changeLicense(v, "cleanup", 0)
	clean.Before = h.now.UnixMilli()
	h.writeLicense(t, clean)
	c.RequestID = rand.Text()
	if _, err := h.licensing.Preview(h.seller, c); !errors.Is(err, access.ErrConflict) {
		t.Fatal("inventory reused after cleanup", err)
	}
	b := h.product(t, "模拟产品二")
	b = h.submit(t, b, api.ProductChange{Action: "policy", Features: sampleFeatures()})
	c.ProductID = b.ID
	if _, err := h.licensing.Preview(h.seller, c); !errors.Is(err, access.ErrConflict) {
		t.Fatal("inventory reused across products", err)
	}
	t.Log("two principals, two tickets, one inventory ID -> one key, one conflict; cleanup and product switch stay blocked")
}

func TestLicenseCutoverFailClosed(t *testing.T) {
	h := licenseFixture(t)
	now := h.now.UnixMilli()
	for label, mutate := range map[string]func(*api.LicenseChange){
		"not stopped":          func(c *api.LicenseChange) { c.Cutover.StoppedAt = 0 },
		"scheduled":            func(c *api.LicenseChange) { c.Cutover.StoppedAt = now + 1 },
		"unknown offline":      func(c *api.LicenseChange) { c.Cutover.OfflineUntil = 0 },
		"one millisecond left": func(c *api.LicenseChange) { c.Cutover.OfflineUntil++ },
		"registration":         func(c *api.LicenseChange) { c.Cutover.RegistrationDenied = false },
		"heartbeat":            func(c *api.LicenseChange) { c.Cutover.HeartbeatDenied = false },
		"renewal":              func(c *api.LicenseChange) { c.Cutover.RenewalDenied = false },
		"unknown term":         func(c *api.LicenseChange) { c.Cutover.ExpiresAt = 0 },
		"unactivated":          func(c *api.LicenseChange) { c.Cutover.PreviousState = "unactivated" },
		"revoked":              func(c *api.LicenseChange) { c.Cutover.PreviousState = "revoked" },
		"expired":              func(c *api.LicenseChange) { c.Cutover.ExpiresAt = now },
		"subsecond":            func(c *api.LicenseChange) { c.Cutover.ExpiresAt = now + 999 },
		"free text":            func(c *api.LicenseChange) { c.Cutover.Reference = "external-identity" },
		"batch":                func(c *api.LicenseChange) { c.Count = 2 },
		"override":             func(c *api.LicenseChange) { c.Terms.DurationSeconds = 1 },
		"wrong action": func(c *api.LicenseChange) {
			c.Action = "renew"
			c.ID = "other"
			c.Revision = 1
			c.Terms = nil
			c.Count = 0
			c.Seconds = 1
		},
	} {
		c := h.cutover()
		mutate(&c)
		if _, err := h.licensing.Preview(h.seller, c); !errors.Is(err, access.ErrInvalid) {
			t.Error(label, err)
		}
	}
	c := h.cutover()
	c.Cutover.ExpiresAt = now + 1500
	cmd := h.command(t, h.seller, c)
	h.now = h.now.Add(501 * time.Millisecond)
	if _, err := h.licensing.Apply(h.seller, cmd); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("expired during review", err)
	}
	page, err := h.licensing.Search(h.seller, api.LicenseQuery{ProductID: c.ProductID, Limit: 10})
	if err != nil || page.Total != 0 {
		t.Fatal(page, err)
	}
}
