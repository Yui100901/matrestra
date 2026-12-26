package host

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type reviewSource func(context.Context, api.ReviewQuery) (api.ReviewPage, error)

func checkReview(t *testing.T, source reviewSource, actor context.Context, id, kind string, approve, reject bool) {
	t.Helper()
	p, err := source(actor, api.ReviewQuery{})
	if err != nil || p.More || p.Total != len(p.Items) || id == "" && p.Total != 0 || id != "" && p.Total != 1 {
		t.Fatal("review list", p, err)
	}
	if id != "" {
		v := p.Items[0]
		if v.ID != id || v.Kind != kind || v.Object == "" || v.CanApprove != approve || v.CanReject != reject {
			t.Fatal("available actions", v)
		}
	}
	count, err := source(actor, api.ReviewQuery{SummaryOnly: true})
	if err != nil || count.More || count.Total != p.Total || len(count.Items) != 0 {
		t.Fatal("workbench", count, err)
	}
}

func TestReviewTasksProduction(t *testing.T) {
	h := newApproval(t)
	p := h.previewRelease(t, releaseInput(h.file.ID, "", h.target))
	m, only := h.account(t, "releaseonly")
	role := h.create(t, "纯生产审批", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	b := h.bind(t, m, role, projects.Scope(p.ProjectID))
	source := h.svc.ReleaseReviews
	checkReview(t, source, only, "", "", false, false)
	r := h.transitionRelease(t, h.actor, p, "request")
	checkReview(t, source, h.actor, "", "", false, false)
	checkReview(t, source, only, r.ID, "release", true, true)
	if _, err := h.svc.Tasks(only, api.TaskQuery{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("build access", err)
	}
	other, outsider := h.account(t, "elsewhere")
	project := h.changeProject(t, api.ProjectChange{Action: "create", Name: "无关项目"})
	h.bind(t, other, role, projects.Scope(project.ID))
	checkReview(t, source, outsider, "", "", false, false)
	if err := h.s.Withdraw(h.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	if page, err := source(only, api.ReviewQuery{}); !errors.Is(err, access.ErrDenied) || page.Total != 0 {
		t.Fatal("lost project scope", page, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	checkReview(t, source, h.reviewer, r.ID, "release", false, true)
	detail, err := h.svc.ReleaseDetail(h.reviewer, r.ReleaseRef)
	if err != nil || !slices.Equal(detail.Actions, []string{"reject"}) {
		t.Fatal(detail.Actions, err)
	}
	if h.switches != 0 {
		t.Fatal("read triggered deployment")
	}
	h.now = h.now.Add(31 * time.Minute)
	checkReview(t, source, h.reviewer, "", "", false, false)
}

func TestReviewTasksFreezePagination(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, nodes.Bundle)
	s := nodeService(h)
	_, owner, _ := h.operator(t, "requester", "nodes.types", "nodes.create", "nodes.define", "nodes.read", "nodes.manage", "nodes.groups", "nodes.approve")
	_, reviewer, _ := h.operator(t, "reviewer", "nodes.read", "nodes.approve")
	n := addNode(t, s, owner, nodeType(t, s, owner, "控制器"), "一号")
	g := saveGroup(t, s, owner, api.NodeGroup{Name: "设备组", Members: []api.NodePlacement{{ID: n.ID, Revision: n.Revision}}})
	var ids []string
	for range 101 {
		x, err := s.Freeze(owner, g)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, x.ID)
	}
	slices.Sort(ids)
	slices.Reverse(ids)
	checkReview(t, s.FreezeReviews, owner, "", "", false, false)
	if _, err := s.FreezeDetail(owner, api.FreezeRef{ID: ids[0]}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	var seen []string
	q := api.ReviewQuery{}
	for {
		page, err := s.FreezeReviews(reviewer, q)
		if err != nil || page.Total != len(ids) || len(page.Items) != min(30, len(ids)-len(seen)) {
			t.Fatal(q, page.Total, len(page.Items), err)
		}
		for _, item := range page.Items {
			if !item.CanApprove || item.CanReject || item.Object != g.ID {
				t.Fatal(item)
			}
			seen = append(seen, item.ID)
			q.Before, q.ID = item.CreatedAt, item.ID
		}
		if !page.More {
			break
		}
	}
	if !slices.Equal(seen, ids) {
		t.Fatal("cursor skipped or repeated a tied ID")
	}
	last := ids[len(ids)-1]
	v, err := s.FreezeDetail(reviewer, api.FreezeRef{ID: last})
	if err != nil || v.ID != last || v.Group.ID != g.ID {
		t.Fatal(v, err)
	}
	approveTargets(t, s, reviewer, last)
	p, err := s.FreezeReviews(reviewer, api.ReviewQuery{SummaryOnly: true})
	if err != nil || p.Total != 100 || len(p.Items) != 0 || p.More {
		t.Fatal(p, err)
	}
	for i, q := range []api.ReviewQuery{{Before: -1}, {ID: last}, {Before: 1}} {
		if _, err := s.FreezeReviews(reviewer, q); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(i, err)
		}
	}
	g.Name = "目标已更改"
	saveGroup(t, s, owner, g)
	checkReview(t, s.FreezeReviews, reviewer, "", "", false, false)
	if _, err = s.FreezeDetail(reviewer, api.FreezeRef{ID: ids[0]}); err == nil {
		t.Fatal("stale snapshot")
	}
}

func TestReviewTasksAI(t *testing.T) {
	c := controlFlow(t)
	c.set(t, true)
	p := c.submit(t)
	for _, who := range []context.Context{c.manager, c.owner} {
		checkReview(t, c.ControlReviews, who, "", "", false, false)
	}
	checkReview(t, c.ControlReviews, c.reviewer, p.ID, "run_execution_flow", true, true)
	c.set(t, false)
	checkReview(t, c.ControlReviews, c.reviewer, "", "", false, false)
	c.set(t, true)
	p = c.submit(t)
	c.Flows = nil // provider unavailable while the proposal remains pending
	checkReview(t, c.ControlReviews, c.reviewer, p.ID, "run_execution_flow", false, true)
	detail, err := c.ControlHistory(c.reviewer, api.ControlQuery{ID: p.ID})
	if err != nil || len(detail.Items) != 1 || !detail.Items[0].CanReview || detail.Items[0].CanApprove || detail.Items[0].RunID != "" {
		t.Fatal(detail, err)
	}
	c.decide(t, c.reviewer, p, "reject")
	checkReview(t, c.ControlReviews, c.reviewer, "", "", false, false)
	h := assistantToolsLab(t)
	h.configure(t, true)
	draft := h.submit(t, "template")
	manager, err := h.s.Me(h.manager)
	if err != nil {
		t.Fatal(err)
	}
	h.bind(t, manager.Member, h.create(t, "兼任复核人", "ai.use", "ai.approve"), domain.Whole)
	for _, who := range []context.Context{h.manager, h.editor} {
		checkReview(t, h.ProposalReviews, who, "", "", false, false)
	}
	checkReview(t, h.ProposalReviews, h.reviewer, draft.ID, "graph.save_draft", true, true)
	h.approved(t, draft)
	checkReview(t, h.ProposalReviews, h.reviewer, "", "", false, false)
}

func TestReviewTasksContainers(t *testing.T) {
	h := newContainerLab(t, "production")
	source := h.service.ContainerReviews
	capture := h.apply(t, h.capture(t), h.actor, "request")
	checkReview(t, source, h.actor, "", "", false, false)
	checkReview(t, source, h.reviewer, capture.ID, "capture", true, true)
	var limited []context.Context
	for i, only := range []string{"delivery.approve", "containers.approve"} {
		_, who, _ := h.operator(t, fmt.Sprintf("partial%d", i), "projects.read", "delivery.read", "delivery.artifacts", "containers.read", only)
		limited = append(limited, who)
	}
	denied := func() {
		t.Helper()
		for _, who := range limited {
			if page, err := source(who, api.ReviewQuery{}); !errors.Is(err, access.ErrDenied) || page.Total != 0 || len(page.Items) != 0 {
				t.Fatal("missing approval grant", page, err)
			}
		}
	}
	denied()
	if h.runtime.captures != 0 {
		t.Fatal("read triggered capture")
	}
	approved := h.apply(t, capture, h.reviewer, "approve")
	h.apply(t, h.get(t, approved.ID), h.actor, "execute")
	h.worker.Cycle(t.Context())
	restore := h.apply(t, h.restore(t, h.get(t, capture.ID).PackageID), h.actor, "request")
	denied()
	checkReview(t, source, h.reviewer, restore.ID, "restore", true, true)
	if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	checkReview(t, source, h.reviewer, restore.ID, "restore", false, true)
	if h.runtime.restores != 0 {
		t.Fatal("read triggered restore")
	}
}
