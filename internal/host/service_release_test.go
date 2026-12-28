package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestServiceReleaseSeparatesActivationFromAttempt(t *testing.T) {
	h := newTransfers(t, "test")
	first := h.enqueue(t)
	h.worker.Cycle(t.Context())
	h.now = h.now.Add(time.Second)
	h.svc.Transfer = func(session sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		reply, err := h.remote(session, r)
		if r.Action == "stage" {
			reply.State = "aborted"
		}
		return reply, err
	}
	last := h.enqueue(t)
	h.worker.Cycle(t.Context())
	h.svc.Transfer = func(sshexec.Session, relay.Transfer) (relay.Receipt, error) {
		t.Fatal("unexpected remote inspection")
		return relay.Receipt{}, nil
	}
	c := h.target.DeployConfig
	c.ID, c.Revision, c.Name = "", 0, "同目录不同实例"
	alias, err := h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	in := api.DeployTargetsQuery{ID: c.ProjectID, Releases: true, Environment: "prod"}
	_, reader, _ := h.operator(t, "readrelease", "projects.read", "delivery.read", "delivery.artifacts")
	page, err := h.svc.TargetList(reader, in)
	if err != nil || len(page.Releases) != 2 || page.CanDeploy {
		t.Fatal(page, err)
	}
	for _, r := range page.Releases {
		if r.TargetID == alias.ID {
			if r.Active != nil || r.Latest != nil {
				t.Fatal("alias leaked release", r)
			}
			continue
		}
		if r.TargetID != h.target.ID || r.Revision != h.target.Revision || r.Active == nil || r.Active.ID != first.ID || r.Active.Health != "passed" || r.Active.ArtifactID != h.file.ID || r.Latest == nil || r.Latest.ID != last.ID || r.Latest.Status != "failed" || r.Latest.Run != nil {
			t.Fatal("release changed on failed staging", r.Active, r.Latest)
		}
	}
	if p, err := h.svc.Targets(reader, api.ProjectRef{ID: c.ProjectID}); err != nil || p.Releases != nil {
		t.Fatal("ordinary target selector loaded releases", p, err)
	}
	in.Environment = "test"
	if p, err := h.svc.TargetList(reader, in); err != nil || len(p.Releases) != 0 {
		t.Fatal("other environment", p, err)
	}
	if p, err := h.svc.Overview(reader, api.DeliveryOverviewQuery{ProjectID: c.ProjectID, Environment: "test"}); err != nil || len(p.Deployments) != 0 {
		t.Fatal("other deployment environment", p, err)
	}
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	in.Environment = "prod"
	if p, err := h.svc.TargetList(reader, in); err != nil || len(p.Releases) != 0 || len(p.Targets) != 0 {
		t.Fatal("machine grant revoked", p, err)
	}
}

func TestServiceReleaseShowsActivatedUnhealthy(t *testing.T) {
	h := newTransfers(t, "test")
	h.svc.Transfer = func(session sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		reply, err := h.remote(session, r)
		if r.Action == "activate" {
			reply.State = "unhealthy"
		}
		return reply, err
	}
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	p, err := h.svc.TargetList(h.actor, api.DeployTargetsQuery{ID: h.target.ProjectID, Releases: true})
	if err != nil || len(p.Releases) != 1 {
		t.Fatal(p, err)
	}
	r := p.Releases[0]
	if r.Active == nil || r.Active.ID != ref.ID || r.Active.Health != "failed" || r.Latest == nil || r.Latest.Status != "failed" {
		t.Fatal(r.Active, r.Latest)
	}
}

func TestDeliveryOverviewUsesOriginalEnvironmentBeforeLimit(t *testing.T) {
	h := newTransfers(t, "test", "delivery.build")
	project := h.target.ProjectID
	profile := api.BuildProfile{ID: rand.Text(), Name: "编译", Machine: h.target.Machine, ProjectID: project, Timeout: 60, Script: "echo isolated"}
	var first string
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for i := range 5 {
			if i < 2 {
				if i == 1 {
					profile.Machine.Environment = "test"
				}
				profile.Revision++
				raw, err := json.Marshal(struct{ Definition api.BuildProfile }{profile})
				if err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_profiles(space_id,project_id,id,revision,snapshot) VALUES(?,?,?,?,?)", h.space, project, profile.ID, profile.Revision, raw); err != nil {
					return err
				}
			}
			b := api.BuildResult{ID: rand.Text(), ProjectID: project, ProfileID: profile.ID, ProfileRevision: profile.Revision, NodeID: profile.Machine.Target, RunID: rand.Text(), Step: "build", Iteration: 1, StartedAt: h.now.UnixMilli() + int64(i), Status: "failed", Log: "private-log"}
			if i == 0 {
				first = b.ID
			}
			raw, err := json.Marshal(b)
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,?,?,?,?)", h.space, project, b.ID, b.StartedAt, b.Status, raw, b.StartedAt); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	in := api.DeliveryOverviewQuery{ProjectID: project, Environment: "prod"}
	p, err := h.svc.Overview(h.actor, in)
	if err != nil || len(p.Builds) != 1 || p.Builds[0].ID != first || !strings.HasSuffix(p.Builds[0].Name, profile.Name) || p.Builds[0].Run != nil {
		t.Fatal("historical environment", p, err)
	}
	in.Environment = "test"
	p, err = h.svc.Overview(h.actor, in)
	if err != nil || len(p.Builds) != 3 || p.Builds[0].At != h.now.UnixMilli()+4 {
		t.Fatal("new environment", p, err)
	}
}
