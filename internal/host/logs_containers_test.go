//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/services"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type containerLogFixture struct {
	control.Engine
	calls        int
	beforeReturn func()
}

func (f *containerLogFixture) Logs(_ context.Context, id string, pos engine.LogPosition) (engine.LogPage, error) {
	if id != strings.Repeat("c", 64) || pos.Count != int64(f.calls) {
		return engine.LogPage{}, access.ErrInvalid
	}
	f.calls++
	if f.beforeReturn != nil {
		f.beforeReturn()
	}
	return engine.LogPage{
		Next:  engine.LogPosition{Stamp: "2026-01-01T00:00:00Z", Count: pos.Count + 1},
		Lines: []engine.LogLine{{Text: "started"}, {Text: "password=private"}},
	}, nil
}

func TestContainerLogPermissions(t *testing.T) {
	h := newStagedContainerLab(t, "production", "test", services.Bundle, logs.Bundle)
	h.bind(t, h.user, h.create(t, "log-collector", "logs.read", "logs.manage", "logs.collect", "logs.create"), domain.Whole)
	member, viewer, _ := h.operator(t, "viewer", "logs.read", "nodes.read")
	project := h.create(t, "visible-project", "projects.read", "delivery.read", "delivery.artifacts", "containers.read")
	// Identical points on a different project must not cover this source.
	h.bind(t, member, project, projects.Scope("other"))
	_, noNode, _ := h.operator(t, "nonode", "logs.read", "projects.read", "delivery.read", "delivery.artifacts", "containers.read")
	_, noEngine, _ := h.operator(t, "noengine", "logs.read", "logs.manage", "nodes.read", "projects.read", "delivery.read", "delivery.artifacts")
	s := &stream.Service{Runtime: h.roleLab.runtime(), Providers: map[string]stream.Adapter{}}
	ports := &featurePorts{logs: s}
	ports.shareContainerLogs(h.service)
	docker := new(containerLogFixture)
	connect := h.service.Connect
	connections := 0
	h.service.Connect = func(ctx context.Context, a access.Subject, target remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		connections++
		if a.Member != h.user.ID || target.Binding.NodeID != h.target.Machine.Target || p.Project != h.source.ProjectID {
			t.Fatal("viewer substituted for collector, host or project")
		}
		return connect(ctx, a, target, p, guard, func(control.Engine) error { return do(docker) })
	}
	src := api.LogSource{Name: "fixed application", Kind: "container", Target: h.target.ID, Selector: strings.Repeat("c", 64), Enabled: true}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.Providers[src.Kind].Resources(ctx, tx, "foreign", src); !errors.Is(err, access.ErrDenied) {
			t.Fatal("cross-space target", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Apply(h.actor, api.LogApply{Source: src}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("enabled without confirmation", err)
	}
	ticket, err := s.Review(h.actor, api.LogReview{Source: src})
	if err != nil {
		t.Fatal("register", err)
	}
	saved, err := s.Apply(h.actor, api.LogApply{Source: src, Token: ticket.Token})
	if err != nil {
		t.Fatal("activate", err)
	}
	req := api.LogRequest{LogRef: saved.LogRef, Position: "tail"}
	for _, ctx := range []context.Context{viewer, noNode, noEngine} {
		if got, err := s.List(ctx); err != nil || len(got.Items) != 0 {
			t.Fatal("inaccessible container in list", err)
		}
		if _, err = s.Open(ctx, req); !errors.Is(err, access.ErrDenied) {
			t.Fatal("inaccessible stream", err)
		}
	}
	sc := projects.Scope(h.source.ProjectID)
	grant := h.bind(t, member, project, sc)
	if got, err := s.List(viewer); err != nil || len(got.Items) != 1 || !got.Items[0].Available {
		t.Fatal("viewer without SSH", err)
	}
	open := func(ctx context.Context) api.LogCursor {
		t.Helper()
		v, err := s.Open(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	cursor, owner := open(viewer), open(h.actor)
	if connections != 0 {
		t.Fatal("registration, list or subscription started SSH")
	}
	if b, err := s.Poll(viewer, cursor); err != nil || len(b.Lines) != 2 || b.Lines[1].Text != "[已脱敏]" {
		t.Fatal("redacted result", err)
	}
	if b, err := s.Poll(h.actor, owner); err != nil || len(b.Lines) != 2 || connections != 1 {
		t.Fatal("shared window", err, connections)
	}
	assertDenied := func(ctx context.Context, c api.LogCursor) {
		t.Helper()
		if b, err := s.Poll(ctx, c); !errors.Is(err, access.ErrDenied) || len(b.Lines) != 0 {
			t.Fatal("stale permission delivered data", err)
		}
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	h.bind(t, member, project, sc)
	assertDenied(viewer, cursor)
	cursor = open(viewer)
	h.service.Policies[0].Revision++
	assertDenied(viewer, cursor)
	assertDenied(h.actor, owner)
	if _, err = s.Open(viewer, req); !errors.Is(err, access.ErrDenied) || connections != 1 {
		t.Fatal("policy drift", err)
	}
	// A fresh review pins the new policy. Withdrawal while waiting for
	// the daemon must discard the result even if the adapter returned data.
	ticket, err = s.Review(h.actor, api.LogReview{Source: saved})
	if err != nil {
		t.Fatal(err)
	}
	saved, err = s.Apply(h.actor, api.LogApply{Source: saved, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	req.LogRef, docker.calls = saved.LogRef, 0
	cursor = open(viewer)
	b, err := s.Poll(viewer, cursor)
	if err != nil || len(b.Lines) != 2 {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Second)
	docker.beforeReturn = func() {
		if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
			t.Fatal(err)
		}
	}
	assertDenied(viewer, b.Cursor)
	if connections != 3 || docker.calls != 2 {
		t.Fatal("unexpected retries", connections, docker.calls)
	}
	h.activate(t, "containers", false)
	if got, err := s.List(noEngine); err != nil || len(got.Items) != 0 || slices.Contains(got.Kinds, "container") {
		t.Fatal("disabled provider exposed project metadata", err)
	}
}
