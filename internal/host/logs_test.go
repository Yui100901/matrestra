package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/services"
	service "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLogSubscriptions(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, logs.Bundle)
	_, owner, ownerRole := h.operator(t, "collector", "services.read", "logs.read", "logs.create", "logs.collect", "logs.manage", "logs.filter", "logs.export")
	var viewers []context.Context
	var roles []api.Binding
	for i := range 5 {
		_, reader, binding := h.operator(t, fmt.Sprintf("reader%d", i), "services.read", "logs.read")
		viewers = append(viewers, reader)
		roles = append(roles, binding)
	}
	var calls atomic.Int32
	s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"service": stream.Stored(h.runtime(), "services",
		func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
			return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
		},
		func(ctx context.Context, tx *sql.Tx, space, id string, c contract.Cursor) (contract.Batch, error) {
			calls.Add(1)
			c.Offset++
			return contract.Batch{Next: c, Lines: []contract.Entry{{Text: "request completed"}, {Text: "token=private"}}}, nil
		})}}
	save := func(v api.LogSource) api.LogSource {
		t.Helper()
		review, err := s.Review(owner, api.LogReview{Source: v})
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.Apply(owner, api.LogApply{Source: v, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := save(api.LogSource{Name: "watch", Kind: "service", Target: "example", Enabled: true})
	_, register, _ := h.operator(t, "register", "services.read", "logs.create")
	duplicate := api.LogSource{Name: "new", Kind: "service", Target: v.Target}
	for _, tc := range []struct {
		ctx  context.Context
		want error
	}{{register, access.ErrDenied}, {owner, access.ErrConflict}} {
		if _, err := s.Review(tc.ctx, api.LogReview{Source: duplicate}); !errors.Is(err, tc.want) {
			t.Fatalf("duplicate review: got %v, want %v", err, tc.want)
		}
		if _, err := s.Apply(tc.ctx, api.LogApply{Source: duplicate}); !errors.Is(err, tc.want) {
			t.Fatalf("duplicate registration: got %v, want %v", err, tc.want)
		}
	}
	open := func(ctx context.Context, filter string) api.LogCursor {
		t.Helper()
		c, err := s.Open(ctx, api.LogRequest{LogRef: v.LogRef, Filter: filter, Position: "start"})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	var cursors []api.LogCursor
	for _, ctx := range viewers {
		cursors = append(cursors, open(ctx, ""))
	}
	if _, err := s.Open(viewers[0], api.LogRequest{LogRef: v.LogRef, Filter: "abc", Position: "tail"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("filter", err)
	}
	if _, err := s.Export(viewers[0], cursors[0]); !errors.Is(err, access.ErrDenied) {
		t.Fatal("export", err)
	}
	if _, err := s.Poll(viewers[1], cursors[0]); !errors.Is(err, access.ErrDenied) {
		t.Fatal("token replay", err)
	}
	var group sync.WaitGroup
	for i, ctx := range viewers {
		group.Go(func() {
			p, err := s.Poll(ctx, cursors[i])
			if err != nil || len(p.Lines) != 2 || p.Lines[1].Text != "[已脱敏]" {
				t.Error("read", err)
				return
			}
			cursors[i] = p.Cursor
		})
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatal("coalescing", calls.Load())
	}
	filtered := open(owner, "completed")
	if p, err := s.Export(owner, filtered); err != nil || len(p.Lines) != 1 || p.Lines[0].Text != "request completed" {
		t.Fatal("reviewed export", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(roles[1])); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Second)
	if _, err := s.Poll(viewers[1], cursors[1]); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
	if p, err := s.Poll(viewers[0], cursors[0]); err != nil || len(p.Lines) != 2 || p.Cursor.After != 4 {
		t.Fatal("continuation", err)
	}
	h.activate(t, "logs", false)
	h.activate(t, "logs", true)
	if _, err := s.Poll(viewers[0], cursors[0]); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old generation", err)
	}
	newer := open(owner, "")
	v.Enabled = false
	v = save(v)
	if _, err := s.Poll(owner, newer); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disabled", err)
	}
	v.Enabled = true
	v = save(v)
	newer = open(viewers[0], "")
	if err := h.s.Withdraw(h.admin, withdraw(ownerRole)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Poll(viewers[0], newer); !errors.Is(err, access.ErrDenied) {
		t.Fatal("collector revoked", err)
	}
}

func TestLogSourceDraftAndCollectorImpact(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, logs.Bundle)
	member, actor, grant := h.operator(t, "collect", "services.read", "logs.read", "logs.create", "logs.collect", "logs.manage")
	_, editor, _ := h.operator(t, "register", "services.read", "logs.create", "logs.manage", "logs.read")
	second := mustLogin(t, h.s, "east", "collect", operatorProof().Password)
	adapter := stream.Stored(h.runtime(), "services", func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
		if v.Target == "missing" {
			return access.ObjectCheck{}, sql.ErrNoRows
		}
		return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
	}, func(context.Context, *sql.Tx, string, string, contract.Cursor) (contract.Batch, error) {
		t.Fatal("saving a source must not read logs")
		return contract.Batch{}, nil
	})
	s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"task": adapter}}
	v := api.LogSource{Name: "手动登记", Kind: "task", Target: "T-01"}
	denied := func(ctx context.Context, source api.LogSource, token string, want error) {
		t.Helper()
		out, err := s.Apply(ctx, api.LogApply{Source: source, Token: token})
		if !errors.Is(err, want) || out.ID != "" {
			t.Fatal("unexpected outcome", source.Kind, err)
		}
	}
	bad := v
	bad.Target = "示例 错误编号"
	denied(editor, bad, "", access.ErrInvalid)
	bad.Target = "missing"
	denied(editor, bad, "", access.ErrDenied)
	bad = v
	bad.NotifyCollector = true
	denied(editor, bad, "", access.ErrInvalid)
	saved, err := s.Apply(editor, api.LogApply{Source: v})
	if err != nil || saved.Enabled || saved.Revision != 1 || saved.ID == "" {
		t.Fatal(saved, err)
	}
	denied(editor, v, "", access.ErrConflict)
	if _, err = s.Open(editor, api.LogRequest{LogRef: saved.LogRef, Position: "start"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("draft opened", err)
	}
	saved.Name = "修改停用的来源"
	v, err = s.Apply(editor, api.LogApply{Source: saved})
	if err != nil || v.Revision != 2 {
		t.Fatal(err)
	}
	denied(editor, saved, "", access.ErrConflict)
	bad = v
	bad.Target = "T-02"
	denied(actor, bad, "", access.ErrInvalid)
	bad = v
	bad.Selector = "alternate"
	denied(actor, bad, "", access.ErrInvalid)
	v.Enabled = true
	if _, err = s.Review(editor, api.LogReview{Source: v}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("issued without collector grant", err)
	}
	denied(actor, v, "", access.ErrDenied)
	ticket := func() string {
		t.Helper()
		r, err := s.Review(actor, api.LogReview{Source: v})
		if err != nil || r.Token == "" {
			t.Fatal("impact", err)
		}
		return r.Token
	}
	ack := ticket()
	denied(second, v, ack, access.ErrDenied)
	changed := v
	changed.Name = "改名"
	denied(actor, changed, ack, access.ErrConflict)
	if err = h.s.CancelConfirmation(actor, api.CancelTicket{Token: ack}); err != nil {
		t.Fatal(err)
	}
	denied(actor, v, ack, access.ErrDenied)
	ack = ticket()
	h.now = h.now.Add(2 * time.Minute)
	denied(actor, v, ack, access.ErrDenied)
	ack = ticket()
	enabled, err := s.Apply(actor, api.LogApply{Source: v, Token: ack})
	if err != nil || !enabled.Enabled {
		t.Fatal("activation", err)
	}
	denied(actor, v, ack, access.ErrConflict)
	v = enabled
	denied(actor, v, "", access.ErrDenied)
	v.Enabled = false
	denied(actor, v, "", access.ErrDenied)
	ack = ticket()
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	denied(actor, v, ack, access.ErrDenied)
	var count int
	for action, want := range map[string]int{"logs.save": 1, "impact.consume": 1, "confirmation.consume": 0} {
		if err = h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action=? AND subject=? AND outcome='ok'", action, member.ID).Scan(&count); err != nil || count != want {
			t.Fatal("audit", action, count, err)
		}
	}
	h.now = h.now.Add(24 * time.Hour)
	denied(editor, v, "", access.ErrSession)
}

// Real source authorization, subscriptions and database. Only the upstream
// reader is controlled. Never save upstream error strings or log contents.
func TestLogSourceCollectionStatus(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle, logs.Bundle)
	_, owner, ownerRole := h.operator(t, "collector", "services.read", "logs.read", "logs.create", "logs.collect", "logs.manage")
	_, reader, _ := h.operator(t, "reader", "logs.read", "services.read")
	_, limited, _ := h.operator(t, "limited", "logs.read")
	var remoteErr error
	reads := 0
	s := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"service": stream.Stored(h.runtime(), "services",
		func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
			return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
		},
		func(context.Context, *sql.Tx, string, string, contract.Cursor) (contract.Batch, error) {
			reads++
			return contract.Batch{}, remoteErr
		})}}
	save := func(v api.LogSource) api.LogSource {
		t.Helper()
		review, err := s.Review(owner, api.LogReview{Source: v})
		if err != nil {
			t.Fatal(err)
		}
		updated, err := s.Apply(owner, api.LogApply{Source: v, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		return updated
	}
	v := save(api.LogSource{Name: "sample", Target: "example", Kind: "service", Enabled: true})
	state := func(want string, attempt, success int64) {
		t.Helper()
		list, err := s.List(reader)
		if err != nil || len(list.Items) != 1 {
			t.Fatal("source list", err)
		}
		item := list.Items[0]
		if item.CollectionState != want || item.AttemptedAt != attempt || item.CollectedAt != success {
			t.Fatal(want, item)
		}
		if hidden, err := s.List(limited); err != nil || len(hidden.Items) != 0 {
			t.Fatal("missing target right", err)
		}
	}
	state("pending", 0, 0)
	cur, err := s.Open(reader, api.LogRequest{LogRef: v.LogRef, Position: "tail"})
	if err != nil {
		t.Fatal(err)
	}
	state("pending", 0, 0)
	if reads != 0 {
		t.Fatal("list or open triggered collection")
	}
	poll := func() {
		t.Helper()
		_, err := s.Poll(reader, cur)
		if !errors.Is(err, remoteErr) {
			t.Fatal("poll", err)
		}
	}
	poll()
	first := h.now.UnixMilli()
	state("ok", first, first)
	h.now = h.now.Add(100 * time.Millisecond)
	poll()
	if reads != 1 {
		t.Fatal("cache missed")
	}
	state("ok", first, first)
	for i, problem := range []error{stream.ErrOffline, errors.New("private provider response")} {
		remoteErr = problem
		h.now = h.now.Add(2 * time.Second)
		poll()
		state([]string{"offline", "failed"}[i], h.now.UnixMilli(), first)
	}
	remoteErr = nil
	h.now = h.now.Add(2 * time.Second)
	poll()
	latest := h.now.UnixMilli()
	if err := s.Close(reader, cur); err != nil {
		t.Fatal(err)
	}
	state("ok", latest, latest)
	v.Enabled = false
	v = save(v)
	state("disabled", 0, 0)
	v.Enabled = true
	save(v)
	state("pending", 0, 0)
	if err := h.s.Withdraw(h.admin, withdraw(ownerRole)); err != nil {
		t.Fatal(err)
	}
	state("denied", 0, 0)
}
