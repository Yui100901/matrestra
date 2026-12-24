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
		review, err := s.Review(owner, api.LogReview{Source: v, Proof: operatorProof()})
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
