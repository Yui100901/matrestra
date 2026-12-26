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
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryOverviewProject(t *testing.T) {
	h := newApproval(t)
	q := api.DeliveryOverviewQuery{ProjectID: h.target.ProjectID}
	other := h.changeProject(t, api.ProjectChange{Action: "create", Name: "禁交付项目"})
	m, only := h.account(t, "decisiononly")
	h.bind(t, m, h.create(t, "读取所有项目", "projects.read"), projects.Scope(other.ID))
	b := h.bind(t, m, h.create(t, "一个项目的审批人", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve"), projects.Scope(q.ProjectID))
	_, read, _ := h.operator(t, "reader", "projects.read", "delivery.read")
	must := func(ctx context.Context) api.DeliveryOverview {
		t.Helper()
		page, err := h.svc.Overview(ctx, q)
		if err != nil || page.ProjectID != q.ProjectID {
			t.Fatal(page, err)
		}
		return page
	}
	p := h.previewRelease(t, releaseInput(h.file.ID, "", h.target))
	if v := must(only); len(v.Releases) != 0 || !v.CanReadReleases || !v.CanReadArtifacts || v.CanBuild || v.CanRollback {
		t.Fatal("preview or access", v)
	}
	r := h.transitionRelease(t, h.actor, p, "request")
	if v := must(only); len(v.Releases) != 1 || v.Releases[0].ID != r.ID || v.Releases[0].Status != "pending" {
		t.Fatal("missing pending", v)
	}
	q.AccessOnly = true
	if v := must(only); !v.CanReadReleases || len(v.Releases) != 0 {
		t.Fatal("access projection", v)
	}
	q.AccessOnly = false
	if v := must(read); v.CanReadReleases || v.CanReadArtifacts || len(v.Releases)+len(v.Deployments) != 0 {
		t.Fatal("unauthorized summary", v)
	}
	if v, err := h.svc.Overview(only, api.DeliveryOverviewQuery{ProjectID: other.ID}); !errors.Is(err, access.ErrDenied) || v.ProjectID != "" {
		t.Fatal("cross project", v, err)
	}
	h.now = h.now.Add(31 * time.Minute)
	if v := must(only); len(v.Releases) != 1 || v.Releases[0].Status != "expired" {
		t.Fatal("expiry", v)
	}
	if h.sends != 0 || h.switches != 0 {
		t.Fatal("summary caused execution")
	}
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	if v, err := h.svc.Overview(only, q); !errors.Is(err, access.ErrDenied) || len(v.Releases) != 0 {
		t.Fatal("revoked", v, err)
	}
}

func TestDeliveryOverviewDeploymentVisibility(t *testing.T) {
	h := newApproval(t)
	q := api.DeliveryOverviewQuery{ProjectID: h.target.ProjectID}
	p := h.approvedRelease(t, h.reviewer, releaseInput(h.file.ID, "", h.target))
	h.transitionRelease(t, h.actor, p, "execute")
	h.worker.Cycle(t.Context())
	h.worker.Cycle(t.Context())
	v, err := h.svc.Overview(h.actor, q)
	if err != nil || len(v.Deployments) != 1 || v.Deployments[0].Status != "success" || len(v.Releases) != 1 || v.Releases[0].Status != "success" {
		t.Fatal(v, err)
	}
	b, _ := json.Marshal(v)
	for _, s := range []string{"SHA256:", "/srv/", p.ArtifactID, p.Reason, p.Risk, p.Applicant, "fingerprint", "baseline", "comment"} {
		if s != "" && strings.Contains(string(b), s) {
			t.Fatal("unexpected detail in summary", s)
		}
	}
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if v, err = h.svc.Overview(h.actor, q); err != nil || len(v.Deployments) != 0 || len(v.Releases) != 1 {
		t.Fatal("target access vs release access", v, err)
	}
}
