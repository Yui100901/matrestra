package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/api"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The in-memory Compose engine requires exactly one declared key. The
// target's value deliberately differs from the locked repository member.
func TestDeliveryEnvironmentCompose(t *testing.T) {
	for _, stage := range []string{"test", "production"} {
		t.Run(stage, func(t *testing.T) {
			h, engine, m := composeLab(t, stage)
			h.bind(t, h.user, h.create(t, "graph-owner", "projects.read", "projects.manage"), domain.Whole)
			if err := h.svc.EnableEnvironmentFiles(h.keyFor(t, ship.EnvironmentKeyPurpose)); err != nil {
				t.Fatal(err)
			}
			h.graphs.CheckProject = h.projectLab.service.CheckGraphProject
			h.graphs.CheckEnvironmentSources = h.svc.CheckEnvironmentSources
			previous := h.svc.Variables
			h.svc.Variables = func(ctx context.Context, tx *sql.Tx, a access.Subject, scope api.SettingScope) ([]api.Setting, error) {
				base, err := previous(ctx, tx, a, scope)
				if err != nil {
					return nil, err
				}
				base[0].Value = "must-be-overridden"
				return base, nil
			}
			project := h.source.ProjectID
			sha := commitSource(t, h.dir, "PROJECT_VALUE=private-setting-value\nEXTRA=hidden-value\n")
			lock, err := h.svc.Lock(h.actor, api.RepoRef{ProjectID: project, Revision: h.set.Revision})
			if err != nil {
				t.Fatal(err)
			}
			v, err := h.svc.EnvironmentPreview(h.actor, api.GraphEnvironmentQuery{ProjectID: project, Environment: h.target.Machine.Environment,
				Sources: []api.GraphEnvironmentSource{{Kind: "file", LockID: lock.ID, Alias: "app", Commit: sha, Path: "demo.txt"}}})
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := h.service.FreezeCompose(h.actor, m)
			if err != nil {
				t.Fatal(err)
			}
			draft := graphSequence(stackNode(h, manifest))
			draft.Nodes[0].Environment = v.Sources
			saved, err := h.graphs.Save(h.actor, api.SaveGraph{Name: "Stack", ProjectID: project, Draft: draft})
			if err != nil {
				t.Fatal(err)
			}
			preview, err := h.graphs.Preview(h.actor, api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: saved.Name, Draft: draft})
			if err != nil || preview.Plan == nil {
				t.Fatal(err, preview.Issues)
			}
			published, err := h.graphs.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
			if err != nil {
				t.Fatal(err)
			}
			run, err := h.graphs.Start(h.actor, api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: published.Version}, Entry: "entry", Key: "compose"})
			if err != nil {
				t.Fatal(err)
			}
			for range 7 {
				h.worker.Cycle(t.Context())
			}
			detail, err := h.graphs.Progress(h.actor, api.RunRef{ID: run.ID})
			if err != nil || detail.Run.Status != "success" || engine.releases != 1 {
				t.Fatal("stack", err, detail.Run.Status, engine.releases)
			}
			var snapshot []byte
			if err = h.db.Read().QueryRow("SELECT snapshot FROM containers_operations WHERE space_id=? AND id=?", h.space, engine.last.Operation).Scan(&snapshot); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(detail)
			for _, v := range []string{"private-setting-value", "hidden-value"} {
				if bytes.Contains(snapshot, []byte(v)) || bytes.Contains(raw, []byte(v)) {
					t.Fatal("plaintext in stack operation or graph receipt")
				}
			}
		})
	}
}
