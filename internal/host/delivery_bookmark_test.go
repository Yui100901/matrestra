package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
)

// Exercise the delivery-only role through the same host and SSH fixture as
// release approval. No configuration, release, or artifact rights are granted.
func (h *approvalLab) builderBookmark(t *testing.T) {
	t.Helper()
	member, actor := h.account(t, "buildonly")
	role := h.create(t, "仅构建", "projects.read", "delivery.read", "delivery.build")
	project := h.target.ProjectID
	h.bind(t, member, role, projects.Scope(project))
	profile := api.BuildProfile{ID: rand.Text(), Revision: 1, Name: "编译服务", Machine: h.target.Machine, ProjectID: project, Timeout: 60, Script: "echo isolated"}
	raw, err := json.Marshal(struct{ Definition api.BuildProfile }{profile})
	if err != nil {
		t.Fatal(err)
	}
	build := api.BuildResult{ID: "saved-build", ProjectID: project, ProfileID: profile.ID, ProfileRevision: 1, NodeID: profile.Machine.Target, Actor: member.ID, Step: "compile", RunID: "example-run", Iteration: 1, StartedAt: h.now.UnixMilli(), Status: "success", Log: "隔离构建日志"}
	data, err := json.Marshal(build)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_profiles(space_id,project_id,id,revision,snapshot) VALUES(?,?,?,?,?)", h.space, project, profile.ID, 1, raw); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,?,?,?,?)", h.space, project, build.ID, build.StartedAt, build.Status, data, build.StartedAt)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	overview, err := h.svc.Overview(actor, api.DeliveryOverviewQuery{ProjectID: project})
	if err != nil || len(overview.Builds) != 1 || overview.Builds[0].ID != build.ID || overview.CanReadArtifacts {
		t.Fatal("unexpected build-only access", overview, err)
	}
	h.service.DeliveryCards = h.svc.ProjectCards
	page, err := h.service.Search(actor, api.ProjectQuery{Cards: true, Keyword: project})
	if err != nil || len(page.Items) != 1 || page.Items[0].Card.Delivery == nil ||
		page.Items[0].Card.Delivery.LatestKind != "build" || page.Items[0].Card.Delivery.LatestStatus != "success" {
		t.Fatal("build-only card", page, err)
	}
}
