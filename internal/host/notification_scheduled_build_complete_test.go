//go:build complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/ssh"
)

// Only replace the execution of the remote command. The real rule, worker,
// retry fence, build authorization, event projection and inbox are used.
type scheduledNotificationBuild struct {
	buildStep
	profile api.BuildProfile
}

func (b scheduledNotificationBuild) Execute(ctx context.Context, op graphs.Operation) (engine.Result, error) {
	p := b.profile
	now := b.service.Bus.Now().UnixMilli()
	r := api.BuildResult{ID: op.Job.ID, ProjectID: p.ProjectID, ProfileID: p.ID, ProfileRevision: p.Revision,
		NodeID: p.Machine.Target, GraphID: op.Run.GraphID, Version: op.Run.Version, RunID: op.Run.ID, Step: op.Step,
		Iteration: op.Iteration, Actor: op.Actor.Member, Status: "success", StartedAt: now, FinishedAt: now, Log: "private output"}
	if op.Iteration == 1 {
		r.Status, r.Exit = "failed", 75
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return engine.Result{}, err
	}
	err = b.service.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,?,?,?,?)", op.Actor.Space, p.ProjectID, r.ID, now, r.Status, raw, now)
		return err
	})
	result, err := buildOutcome(r, err)
	result.TemporaryFailure = err == nil && op.RetryExit75 && r.Exit == 75
	return result, err
}

func TestNotificationProjectScheduledBuild(t *testing.T) {
	h := externalFixture(t)
	_, actor, _ := h.operator(t, "scheduleowner", "projects.read", "projects.manage", "projects.automate", "catalog.read",
		"nodes.read", "ssh.read", "ssh.use", "delivery.read", "delivery.configure", "delivery.build",
		"engine.read", "engine.edit", "engine.create", "engine.publish", "engine.rules", "engine.invoke", "engine.run")
	_, reader, _ := h.operator(t, "scheduledreader", "projects.read", "delivery.read", "delivery.build", "engine.read", "notifications.receive")
	me, err := h.s.Me(actor)
	if err != nil {
		t.Fatal(err)
	}
	project := h.scope.ProjectID
	g := graphService(t, h.roleLab)
	g.CheckProject = h.projectLab.service.CheckGraphProject
	h.svc.Graph = g
	pin := "SHA256:" + strings.Repeat("A", 43)
	h.svc.Builders = []domain.Builder{{Space: me.Space.ID, Fingerprint: pin, User: "ci"}}
	h.svc.Use = func(_ context.Context, _ *sql.Tx, _ access.Subject, ref api.ProjectUse) error {
		if ref.Target != "builder" || ref.ProjectID != project {
			return access.ErrDenied
		}
		return nil
	}
	h.svc.Freeze = func(_ context.Context, _ *sql.Tx, _ access.Subject, id string) (remote.Target, error) {
		return remote.Target{Binding: api.SSHBinding{SSHConfig: api.SSHConfig{User: "ci", Version: 1}, SSHRef: api.SSHRef{NodeID: id}, Trusted: api.SSHIdentity{Fingerprint: pin}}}, nil
	}
	h.svc.Connect = func(context.Context, access.Subject, remote.Target, func(context.Context, *sql.Tx) error, func(*ssh.Client) error) error {
		return errors.New("connect disabled for local test")
	}
	profile, err := h.svc.ApplyBuild(actor, api.BuildApply{Profile: api.BuildProfile{ProjectID: project, Name: "计划构建", Script: "exit 75", RetrySafe: true, Timeout: 60,
		Machine: api.ProjectUse{ProjectID: project, Target: "builder", Purpose: "AUTOMATE", Field: "summary"}}})
	if err != nil {
		t.Fatal("profile", err)
	}
	if err := g.Install(graphs.Provider{Spec: domain.Shell(), Handler: scheduledNotificationBuild{buildStep{h.svc}, profile}}); err != nil {
		t.Fatal(err)
	}
	s := inboxFixture(t, h.roleLab, featurePorts{delivery: h.svc, engine: g})
	sub := api.NotificationSubscription{Minimum: "normal", ProjectStages: []api.NotificationProjectStage{{ProjectID: project, Stage: "build"}}}
	if _, err := s.Subscribe(reader, sub); err != nil {
		t.Fatal(err)
	}
	node := buildNode(profile, "compile")
	node.RetryExit75 = true
	draft := graphSequence(node)
	draft.Nodes[0].Sources = []string{"CRON"}
	saved, err := g.Save(actor, api.SaveGraph{Name: "定时触发", ProjectID: project, Draft: draft})
	if err != nil {
		t.Fatal("save", err)
	}
	preview, err := g.Preview(actor, api.SaveGraph{Name: saved.Name, ID: saved.ID, Revision: saved.Revision, Draft: draft})
	if err != nil || preview.Plan == nil {
		t.Fatal("preview", preview.Issues, err)
	}
	ref, err := g.Publish(actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal("publish", err)
	}
	lab := &ruleLab{roleLab: h.roleLab, svc: g, operatorCtx: actor}
	rule := lab.enable(t, api.RuleSpec{GraphID: saved.ID, Version: ref.Version, Entry: "entry", Source: "CRON", Cron: "* * * * *", Zone: "UTC"})
	w := work.NewWorker(h.bus)
	g.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	// The first worker tick registers the schedule for the next interval.
	w.Cycle(t.Context())
	h.now = time.UnixMilli(rule.NextAt)
	for range 5 {
		w.Cycle(t.Context())
	}
	runs, err := g.History(reader, api.GraphRef{ID: saved.ID, Version: ref.Version})
	if err != nil || len(runs) != 1 || runs[0].Source != "CRON" || runs[0].Status != "running" {
		t.Fatal("cron before retry", runs, err)
	}
	q := api.NotificationInboxQuery{Source: "projects"}
	if page, err := s.Inbox(reader, q); err != nil || len(page.Items) != 0 {
		t.Fatal("temporary failure produced a receipt", page, err)
	}
	h.now = h.now.Add(time.Second)
	for range 4 {
		w.Cycle(t.Context())
	}
	progress, err := g.Progress(reader, api.RunRef{ID: runs[0].ID})
	if err != nil || len(progress.Attempts) != 2 || progress.Run.Status != "success" {
		t.Fatal("after retry", progress, err)
	}
	page, err := s.Inbox(reader, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].Kind != "success" || page.Items[0].AttemptID != progress.Attempts[1].Operation {
		t.Fatal("wrong receipt", page, err)
	}
}
