package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryOverviewProject(t *testing.T) {
	h := newTransfers(t, "test")
	q := api.DeliveryOverviewQuery{ProjectID: h.target.ProjectID}
	other := h.changeProject(t, api.ProjectChange{Action: "create", Name: "禁交付项目"})
	m, only := h.account(t, "deliveryreader")
	h.bind(t, m, h.create(t, "读取所有项目", "projects.read"), projects.Scope(other.ID))
	b := h.bind(t, m, h.create(t, "项目交付历史", "projects.read", "delivery.read", "delivery.artifacts"), projects.Scope(q.ProjectID))
	_, read, _ := h.operator(t, "reader", "projects.read", "delivery.read")
	must := func(ctx context.Context) api.DeliveryOverview {
		t.Helper()
		page, err := h.svc.Overview(ctx, q)
		if err != nil || page.ProjectID != q.ProjectID {
			t.Fatal(page, err)
		}
		return page
	}
	if v := must(only); len(v.Deployments) != 0 || !v.CanReadArtifacts || v.CanBuild {
		t.Fatal("access", v)
	}
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	if v := must(only); len(v.Deployments) != 1 || v.Deployments[0].ID != ref.ID || v.Deployments[0].Status != "success" {
		t.Fatal("missing deployment", v)
	}
	q.AccessOnly = true
	if v := must(only); !v.CanReadArtifacts || len(v.Deployments) != 0 {
		t.Fatal("access projection", v)
	}
	q.AccessOnly = false
	if v := must(read); v.CanReadArtifacts || len(v.Deployments) != 0 {
		t.Fatal("unauthorized summary", v)
	}
	if v, err := h.svc.Overview(only, api.DeliveryOverviewQuery{ProjectID: other.ID}); !errors.Is(err, access.ErrDenied) || v.ProjectID != "" {
		t.Fatal("cross project", v, err)
	}
	if h.sends != 1 || h.switches != 1 {
		t.Fatal("summary caused an extra execution")
	}
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	if v, err := h.svc.Overview(only, q); !errors.Is(err, access.ErrDenied) || len(v.Deployments) != 0 {
		t.Fatal("revoked", v, err)
	}
}

func TestDeliveryOverviewDeploymentVisibility(t *testing.T) {
	h := newTransfers(t, "test")
	q := api.DeliveryOverviewQuery{ProjectID: h.target.ProjectID}
	h.enqueue(t)
	h.worker.Cycle(t.Context())
	v, err := h.svc.Overview(h.actor, q)
	if err != nil || len(v.Deployments) != 1 || v.Deployments[0].Status != "success" {
		t.Fatal(v, err)
	}
	b, _ := json.Marshal(v)
	for _, s := range []string{"SHA256:", "/srv/", h.file.ID, h.target.Machine.Target, "fingerprint", "baseline", "comment"} {
		if s != "" && strings.Contains(string(b), s) {
			t.Fatal("unexpected detail in summary", s)
		}
	}
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if v, err = h.svc.Overview(h.actor, q); err != nil || len(v.Deployments) != 0 {
		t.Fatal("target access", v, err)
	}
}
