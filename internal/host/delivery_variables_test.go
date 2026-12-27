package host

import (
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestDeliveryVariablesUseMachineEnvironment(t *testing.T) {
	h := newTransfers(t, "test", "projects.settings", "projects.settings_edit", "projects.defaults", "projects.defaults_edit")
	p := h.set.ProjectID
	detail, err := h.service.Detail(h.ctx, api.ProjectRef{ID: p})
	if err != nil {
		t.Fatal(err)
	}
	h.changeProject(t, api.ProjectChange{Action: "environment", ProjectID: p, Revision: detail.Project.Revision, Name: "qa"})
	detail, err = h.service.Detail(h.ctx, api.ProjectRef{ID: p})
	if err != nil || len(detail.Environments) != 1 {
		t.Fatal("environment", err)
	}
	env := detail.Environments[0].ID
	c := h.target.DeployConfig
	c.ID, c.Revision, c.Machine.Environment = "", 0, env
	h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	h.svc.Variables = h.service.DeliveryVariables
	v := api.SettingChange{Name: "port", Kind: "number", Value: "51001", Change: "space"}
	global := publishSetting(t, h.projectLab, h.actor, v)
	v.ProjectID, v.Base, v.Value, v.Change = p, global.SettingRef, "51002", "project"
	project := publishSetting(t, h.projectLab, h.actor, v)
	stale, err := h.svc.PreviewDeploy(h.actor, h.input())
	if err != nil {
		t.Fatal(err)
	}
	v.Environment, v.Base, v.Value, v.Change = env, project.SettingRef, "51003", "environment"
	publishSetting(t, h.projectLab, h.actor, v)
	if _, err = h.svc.ReviewDeploy(h.actor, api.DeployReview{Ref: api.DeployRef{ID: stale.ID, ProjectID: p}}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("stale variables accepted: %v", err)
	}
	_, limited, _ := h.operator(t, "limited", "projects.read", "delivery.read", "delivery.deploy", "delivery.artifacts")
	h.svc.Transfer = func(s remote.Session, r relay.Transfer) (relay.Receipt, error) {
		if len(r.Variables) != 0 || r.EnvironmentSize != 0 || r.EnvironmentDigest != "" {
			t.Error("delivery grant revealed project variables")
		}
		return h.remote(s, r)
	}
	if _, err := h.svc.PreviewDeploy(limited, h.input()); err != nil {
		t.Fatal("limited preview", err)
	}
	const want = "port=\"51003\"\n"
	h.svc.Transfer = func(s remote.Session, r relay.Transfer) (relay.Receipt, error) {
		if r.EnvironmentDigest != domain.EnvironmentDigest([]byte(want)) || r.EnvironmentSize != int64(len(want)) {
			t.Error("environment not pinned")
		}
		if r.Action == "stage" {
			if len(r.Variables) != 1 || r.Variables["port"] != "51003" {
				t.Error("expected environment override")
			}
		} else if len(r.Variables) > 0 {
			t.Error("values outside stage")
		}
		return h.remote(s, r)
	}
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	result, err := h.svc.InspectDeployment(h.actor, ref)
	if err != nil || result.Status != "success" || h.sends != 1 || h.switches != 1 {
		t.Fatal("worker", result.Status, err)
	}
	var raw []byte
	if err := h.db.Read().QueryRow("SELECT snapshot FROM delivery_deployments WHERE space_id=? AND id=?", h.space, ref.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\"51003\"") {
		t.Error("variable leaked to deployment journal")
	}
}
