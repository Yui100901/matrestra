//go:build complete

package host

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type checkLogFixture struct {
	control.Engine
	calls        int
	beforeReturn func()
}

func (f *checkLogFixture) Logs(context.Context, string, engine.LogPosition) (engine.LogPage, error) {
	f.calls++
	if f.beforeReturn != nil {
		f.beforeReturn()
	}
	lines := make([]engine.LogLine, 21)
	lines[0].Text = "error outside last 20"
	lines[1].Text = "password=failed"
	lines[2].Text = "Warning application"
	lines[3].Text = "错误"
	lines[4].Text = "FATAL example"
	return engine.LogPage{Lines: lines}, nil
}

func TestContainerLogCheckPermissions(t *testing.T) {
	h := newStagedContainerLab(t, "test", "test", services.Bundle, logs.Bundle)
	if _, err := h.service.ContainerLogCheck(h.actor, api.ContainerLogQuery{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("optional logs", err)
	}
	h.bind(t, h.user, h.create(t, "register-log", "logs.read", "logs.create", "logs.manage", "logs.collect"), domain.Whole)
	logService := &stream.Service{Runtime: h.roleLab.runtime(), Providers: map[string]stream.Adapter{}}
	ports := &featurePorts{logs: logService}
	ports.shareContainerLogs(h.service)
	fixture := &checkLogFixture{Engine: h.runtime}
	connect := h.service.Connect
	h.service.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return connect(ctx, a, v, p, guard, func(control.Engine) error { return do(fixture) })
	}
	src := api.LogSource{Name: "application diagnostics", Kind: "container", Target: h.source.TargetID, Selector: strings.Repeat("c", 64), Enabled: true}
	ticket, err := logService.Review(h.actor, api.LogReview{Source: src})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := logService.Apply(h.actor, api.LogApply{Source: src, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	q := api.ContainerLogQuery{Target: h.source, ContainerID: src.Selector, Source: saved.LogRef}
	deny := func(v api.ContainerLogQuery) {
		t.Helper()
		if got, err := h.service.ContainerLogCheck(h.actor, v); err == nil || got != (api.ContainerLogCheck{}) {
			t.Fatal("unexpected statistics", got, err)
		}
	}
	deny(q)
	grant := h.bind(t, h.user, h.create(t, "filter-log", "logs.read", "logs.filter"), domain.Whole)
	// Registration binds the collector's current grants. Refresh it after
	// granting additional rights so the subsequent check uses a live source.
	ticket, err = logService.Review(h.actor, api.LogReview{Source: saved})
	if err != nil {
		t.Fatal(err)
	}
	saved, err = logService.Apply(h.actor, api.LogApply{Source: saved, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	q.Source = saved.LogRef
	other := q
	other.ContainerID = strings.Repeat("a", 64)
	deny(other)
	other = q
	other.Target = h.destination
	deny(other)
	other = q
	other.Source.Revision++
	deny(other)
	if fixture.calls != 0 {
		t.Fatal("read before authorization")
	}
	got, err := h.service.ContainerLogCheck(h.actor, q)
	if err != nil || got.Lines != 20 || got.Matched != 3 || got.Errors != 2 || got.Warnings != 1 || !got.Partial {
		t.Fatal("bounded match", got, err)
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "password") || strings.Contains(string(raw), "example") {
		t.Fatal("raw log leaked")
	}
	fixture.beforeReturn = func() {
		if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
			t.Fatal(err)
		}
	}
	deny(q)
	deny(q)
	if fixture.calls != 2 {
		t.Fatal("stale log grant", fixture.calls)
	}
}
