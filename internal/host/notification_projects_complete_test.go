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
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestNotificationProjectProtection(t *testing.T) {
	h := externalFixture(t)
	member, reader, _ := h.operator(t, "projectreader", "notifications.receive")
	grant := h.bind(t, member, h.create(t, "保护结果", "projects.read", "delivery.read", "delivery.artifacts", "delivery.protect"), domain.Whole)
	inbox := inboxFixture(t, h.roleLab, featurePorts{delivery: h.svc})
	project, service := h.scope.ProjectID, h.scope.Service
	target := rand.Text()
	q := api.NotificationInboxQuery{Source: "projects"}
	page, err := inbox.Inbox(reader, q)
	if err != nil || len(page.Projects) != 1 || len(page.Projects[0].Stages) != 1 || page.Projects[0].Stages[0] != "protection" {
		t.Fatal(page, err)
	}
	p := page.Subscription
	p.ProjectStages = []api.NotificationProjectStage{{ProjectID: project, Stage: "protection"}}
	if _, err = inbox.Subscribe(reader, p); err != nil {
		t.Fatal(err)
	}
	err = h.s.Run(reader, "fixture", "notifications.receive", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		policy, _ := json.Marshal(map[string]any{"Actor": a, "Config": api.ProtectionConfig{ProjectID: project, Service: service, Revision: 1, Directory: "/fixture/hidden"}})
		if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_protection(space_id,project_id,service,revision,snapshot,next_at,cleanup_at) VALUES(?,?,?,1,?,0,0)`, a.Space, project, service, policy); err != nil {
			return err
		}
		for _, trigger := range []string{"manual", "schedule"} {
			jobID := rand.Text()
			if trigger == "schedule" {
				jobID = target
			}
			job, _ := json.Marshal(map[string]any{"Actor": a, "Job": api.ProtectionJob{ID: jobID, Trigger: trigger, Kind: "backup"}, "Scope": map[string]any{"Space": a.Space, "Project": project, "Service": service}})
			if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_protection_jobs(space_id,project_id,service,id,created_at,snapshot,status,finished_at,reason)
 VALUES(?,?,?,?,1,?,'failed',10,'fixture-private')`, a.Space, project, service, jobID, job); err != nil {
				return err
			}
			if err := h.svc.NotifyProtection(ctx, tx, a.Space, project, "delivery.protection", jobID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err = inbox.Inbox(reader, q)
	if err != nil || len(page.Items) != 1 || page.Items[0].Target != target || page.Items[0].Level != "failure" || page.Items[0].Service != service {
		t.Fatal(page, err)
	}
	raw, _ := json.Marshal(page)
	if strings.Contains(string(raw), "fixture") {
		t.Fatal("private fields exposed")
	}
	query := api.ProtectionQuery{ProjectID: project, Service: service, JobID: target}
	detail, err := h.svc.ProtectionPage(reader, query)
	if err != nil || len(detail.Jobs) != 1 || detail.Jobs[0].ID != target || detail.JobCount != 1 || detail.CopyCount != 0 || detail.Config != nil || len(detail.Copies) > 0 {
		t.Fatal("exact receipt", detail, err)
	}
	for _, bad := range []api.ProtectionQuery{
		{ProjectID: project, Service: service, JobID: target, JobOffset: 1},
		{ProjectID: project, Service: service, JobID: target, CopyOffset: 1},
		{ProjectID: project, Service: service, JobID: rand.Text()},
		{ProjectID: project, Service: service, JobID: "../job"},
		{ProjectID: project, Service: "different", JobID: target},
	} {
		if _, err := h.svc.ProtectionPage(reader, bad); err == nil {
			t.Fatal("foreign, malformed or ambiguous receipt")
		}
	}
	id := page.Items[0].ID
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ProtectionPage(reader, query); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale task link", err)
	}
	if _, err := inbox.ReadNotifications(reader, api.NotificationRead{IDs: []string{id}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("observed stale read", err)
	}
	if page, err := inbox.Inbox(reader, q); err != nil || len(page.Items) != 0 || len(page.Projects) != 0 || len(page.Subscription.ProjectStages) != 0 {
		t.Fatal(page, err)
	}
}

func TestNotificationProjectStageScope(t *testing.T) {
	for _, v := range []struct {
		provider, stage string
		ok              bool
	}{
		{"delivery.shell", "build", true}, {"containers.build", "build", true}, {"containers.dockerfile", "build", true},
		{"delivery.deploy", "deploy", true}, {"containers.compose", "deploy", true}, {"containers.deploy", "deploy", true},
		{"containers.compose", "rollback", true}, {"delivery.deploy", "rollback", true}, {"containers.deploy", "rollback", false},
		{"delivery.protection", "protection", true}, {"delivery.protection", "deploy", false}, {"engine.wait", "build", false},
	} {
		if projectProvider(v.provider, v.stage) != v.ok {
			t.Fatal(v)
		}
	}
}
