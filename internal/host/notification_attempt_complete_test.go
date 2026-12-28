//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Exercise the current project, published graph and build projection with
// synthetic result rows. No SSH machine or executor is required.
func TestNotificationAutomaticBuild(t *testing.T) {
	h := externalFixture(t)
	_, reader, _ := h.operator(t, "automatic", "projects.read", "projects.manage", "delivery.read", "delivery.build", "engine.read", "engine.edit", "engine.publish", "engine.create", "notifications.receive")
	g := graphService(t, h.roleLab, domain.Shell())
	g.CheckProject = h.projectLab.service.CheckGraphProject
	available := true
	h.svc.Use = func(_ context.Context, _ *sql.Tx, _ access.Subject, ref api.ProjectUse) error {
		if !available || ref.Target != "builder" {
			return access.ErrDenied
		}
		return nil
	}
	project := h.scope.ProjectID
	s := inboxFixture(t, h.roleLab, featurePorts{delivery: h.svc, engine: g})
	sub := api.NotificationSubscription{Minimum: "normal", ProjectStages: []api.NotificationProjectStage{{ProjectID: project, Stage: "build"}}}
	if _, err := s.Subscribe(reader, sub); err != nil {
		t.Fatal(err)
	}
	profile := api.BuildProfile{ProjectID: project, ID: rand.Text(), Revision: 1, Name: "private profile", Script: "private script", Timeout: 60,
		Machine: api.ProjectUse{ProjectID: project, Target: "builder", Purpose: "AUTOMATE", Field: "summary"}}
	draft := graphSequence(buildNode(profile, "compile"))
	draft.Nodes[0].Sources = []string{"MANUAL", "CRON"}
	saved, err := g.Save(reader, api.SaveGraph{Name: "original graph", ProjectID: project, Draft: draft})
	if err != nil {
		t.Fatal("save graph", err)
	}
	preview, err := g.Preview(reader, api.SaveGraph{Name: saved.Name, ID: saved.ID, Revision: saved.Revision, Draft: draft})
	if err != nil || preview.Plan == nil {
		t.Fatal("preview graph", preview.Issues, err)
	}
	if _, err = g.Publish(reader, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest}); err != nil {
		t.Fatal("publish graph", err)
	}
	run, id := rand.Text(), rand.Text()
	err = h.s.Run(reader, "fixture", "notifications.receive", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		raw, _ := json.Marshal(map[string]any{"Definition": profile})
		if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_profiles(space_id,project_id,id,revision,snapshot) VALUES(?,?,?,1,?)`, a.Space, project, profile.ID, raw); err != nil {
			return err
		}
		for _, source := range []string{"MANUAL", "CRON"} {
			job, r := id, run
			if source == "MANUAL" {
				job, r = rand.Text(), rand.Text()
			}
			result, _ := json.Marshal(api.BuildResult{ProjectID: project, ID: job, RunID: r, GraphID: saved.ID, Version: 1, Step: "compile", NodeID: "builder", ProfileID: profile.ID, Status: "failed", Source: source, Log: "private log"})
			if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,1,'failed',?,2)`, a.Space, project, job, result); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO engine_runs(space_id,id,graph_id,version,entry,source,parent,cause,member,actor,request_key,input_digest,status,started_at,finished_at,updated_at,snapshot)
 VALUES(?,?,?,1,'entry',?,'','',?,'{}',?,'','failed',1,2,2,'{}')`, a.Space, r, saved.ID, source, a.Member, job); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO engine_attempts(space_id,run_id,node,iteration,job,generation,recovery,status,input_digest,started_at,finished_at)
 VALUES(?,?,'compile',1,?,1,'query','failed','',1,2)`, a.Space, r, job); err != nil {
				return err
			}
			if err := g.NotifyAttempt(ctx, tx, a.Space, project, "delivery.shell", job); err != nil {
				return err
			}
			if err := g.NotifyAttempt(ctx, tx, a.Space, project, "delivery.deploy", job); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	q := api.NotificationInboxQuery{Source: "projects"}
	page, err := s.Inbox(reader, q)
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	v := page.Items[0]
	if v.RunID != run || v.GraphID != saved.ID || v.Version != 1 || v.AttemptID != id || v.Level != "failure" || v.Stage != "build" {
		t.Fatal(v)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "private") {
		t.Fatal("private build data exposed")
	}
	available = false
	if page, err := s.Inbox(reader, q); err != nil || page.Unread != 0 || len(page.Items) > 0 {
		t.Fatal(page, err)
	}
	if _, err := s.ReadNotifications(reader, api.NotificationRead{IDs: []string{v.ID}, Query: q}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale machine read", err)
	}
}
