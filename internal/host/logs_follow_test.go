//go:build complete

package host

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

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

type automaticEngine struct{ control.Engine }

func (f automaticEngine) Logs(ctx context.Context, selector string, pos engine.LogPosition) (engine.LogPage, error) {
	if selector != "name:orders-api" {
		return engine.LogPage{}, access.ErrInvalid
	}
	return engine.LogPage{Next: engine.LogPosition{Epoch: strings.Repeat("e", 64), Count: 1}, Lines: []engine.LogLine{{Text: "orders ready"}, {Text: "password=hidden"}}}, nil
}

func TestFollowProjectLogsWithoutAnOpenViewer(t *testing.T) {
	h := newStagedContainerLab(t, "production", "test", services.Bundle, logs.Bundle)
	h.bind(t, h.user, h.create(t, "collector", "logs.read", "logs.create", "logs.collect", "logs.manage"), domain.Whole)
	s := &stream.Service{Runtime: h.roleLab.runtime(), Providers: map[string]stream.Adapter{}}
	ports := &featurePorts{logs: s}
	ports.shareContainerLogs(h.service)
	ports.deploymentLogs(s)
	connect := h.service.Connect
	h.service.Connect = func(ctx context.Context, a access.Subject, target remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return connect(ctx, a, target, p, guard, func(control.Engine) error { return do(automaticEngine{}) })
	}
	v := api.LogSource{Kind: "container", Name: "orders", Selector: "name:orders-api", Target: h.target.ID, ProjectID: h.target.ProjectID, DeploymentID: h.target.ID, DeploymentRevision: h.target.Revision, Enabled: true, Follow: true}
	wrong := v
	wrong.ProjectID = "other"
	if _, err := s.Review(h.actor, api.LogReview{Source: wrong}); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("project mismatch: %v", err)
	}
	wrong = v
	wrong.DeploymentRevision++
	if _, err := s.Review(h.actor, api.LogReview{Source: wrong}); !errors.Is(err, access.ErrDenied) {
		t.Fatalf("deployment revision mismatch: %v", err)
	}
	save := func(v api.LogSource) api.LogSource {
		ticket, err := s.Review(h.actor, api.LogReview{Source: v})
		if err != nil {
			t.Fatal("review", err)
		}
		source, err := s.Apply(h.actor, api.LogApply{Source: v, Token: ticket.Token})
		if err != nil {
			t.Fatal("apply", err)
		}
		return source
	}
	v = save(v)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); s.RunFollowers(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(17 * time.Second)
	for {
		all, err := s.List(h.actor)
		if err != nil || len(all.Items) != 1 {
			t.Fatal("source", all, err)
		}
		if all.Items[0].CollectionState == "ok" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no autonomous sample", all.Items[0].CollectionState)
		}
		time.Sleep(200 * time.Millisecond)
	}
	cursor, err := s.Open(h.actor, api.LogRequest{LogRef: v.LogRef, Position: "tail"})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.Poll(h.actor, cursor)
	if err != nil || len(page.Lines) < 2 || page.Lines[0].Text != "orders ready" || page.Lines[1].Text != "[已脱敏]" {
		t.Fatal("redaction", page, err)
	}
	q := api.LogTimelineQuery{ProjectID: v.ProjectID, Service: h.target.Service, Sources: []api.LogRef{v.LogRef}}
	if timeline, err := s.Timeline(h.actor, q); err != nil || len(timeline.Items) < 2 || timeline.Items[0].SourceID != v.ID {
		t.Fatal("real service binding", err, len(timeline.Items))
	}
	v.Enabled = false
	v.Follow = false
	save(v)
	if timeline, err := s.Timeline(h.actor, q); err == nil || len(timeline.Items) != 0 {
		t.Fatal("disabled timeline")
	}
	if _, err = s.Poll(h.actor, cursor); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale stream", err)
	}
}
