package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type incidentLab struct {
	*roleLab
	svc       *monitor.Service
	cases     *monitor.Incidents
	manager   context.Context
	managerID string
	policy    api.ServicePolicy
	ref       api.ServiceIncidentRef
	at        int64
	good      bool
	revision  int64
}

func newIncidentLab(t *testing.T) *incidentLab {
	t.Helper()
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	m, ctx, _ := h.operator(t, "oncall", "services.create", "services.read", "services.manage", "services.probe", "iam.members")
	l := &incidentLab{roleLab: h, cases: monitor.NewIncidents(h.runtime()), manager: ctx, managerID: m.ID, revision: 4}
	l.cases.Host = func(context.Context, *sql.Tx, access.Subject, string) (int64, error) { return l.revision, nil }
	l.svc = &monitor.Service{Runtime: h.runtime(), Index: index.Index, Optional: map[string]monitor.Collector{
		"ssh": {Revision: l.cases.Host, Collect: func(context.Context, access.Subject, api.ServiceAddress, func(context.Context, *sql.Tx) error) api.ServiceObservation {
			if l.good {
				return api.ServiceObservation{Quality: "good"}
			}
			return api.ServiceObservation{Quality: "bad", Cause: "unreachable"}
		}},
	}}
	p := api.ServicePolicy{Name: "网关", Owner: "值班", IntervalSeconds: 60, Failures: 1, Addresses: []api.ServiceAddress{
		{Source: "ssh", Label: "网关主机", Target: "server", TimeoutMS: 1000},
	}}
	var err error
	l.policy, err = l.svc.Apply(ctx, api.ServiceApply{Policy: p})
	if err != nil {
		t.Fatal(err)
	}
	detail := l.probe(t)
	if len(detail.Incidents) != 1 || len(detail.Events) != 1 || detail.Incidents[0].State != "open" {
		t.Fatal(detail)
	}
	l.ref = api.ServiceIncidentRef{ServiceID: l.policy.ID, IncidentID: detail.Incidents[0].ID}
	l.at = detail.Events[0].At
	return l
}

func (l *incidentLab) probe(t *testing.T) api.ServiceDetail {
	t.Helper()
	d, err := l.svc.Probe(l.manager, api.ServiceRef{ID: l.policy.ID, Revision: l.policy.Revision})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (l *incidentLab) command(t *testing.T, ctx context.Context, in api.ServiceIncidentApply, want error) api.ServiceIncidentCase {
	t.Helper()
	in.ServiceIncidentRef = l.ref
	out, err := l.cases.Apply(ctx, in)
	if !errors.Is(err, want) {
		t.Fatalf("%s revision %d: got %v want %v", in.Action, in.Revision, err, want)
	}
	if err != nil && (len(out.Candidates) > 0 || len(out.History) > 0) {
		t.Fatal("denied change leaked detail")
	}
	return out
}

func TestServiceIncidentCollaboration(t *testing.T) {
	l := newIncidentLab(t)
	recipient, ctx := l.account(t, "responder")
	role := l.create(t, "处理指定故障", "services.read", "services.manage")
	grant := l.bind(t, recipient, role, contract.Scope(l.policy.ID))
	other, otherCtx := l.account(t, "outsider")
	l.bind(t, other, role, contract.Scope("another-service"))
	_, reader, _ := l.operator(t, "observer", "services.read")
	if _, err := l.cases.Detail(otherCtx, l.ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign service", err)
	}
	if _, err := l.cases.Detail(l.manager, api.ServiceIncidentRef{ServiceID: l.policy.ID, IncidentID: "elsewhere"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	initial, err := l.cases.Detail(ctx, l.ref)
	if err != nil || !initial.CanClaim || initial.CanManage || initial.State != "unclaimed" || len(initial.Candidates) != 0 {
		t.Fatal(initial, err)
	}
	l.command(t, reader, api.ServiceIncidentApply{Action: "claim"}, access.ErrDenied)
	c := l.command(t, l.manager, api.ServiceIncidentApply{Action: "claim"}, nil)
	if c.State != "handling" || c.Revision != 1 || c.CanClaim || !c.CanManage || len(c.Candidates) != 1 ||
		c.Owner != "本人" || c.Candidates[0].ID != recipient.ID || len(c.TaskSources) != 0 {
		t.Fatal(c)
	}
	l.command(t, ctx, api.ServiceIncidentApply{Action: "claim"}, access.ErrConflict)
	l.command(t, ctx, api.ServiceIncidentApply{Action: "note", Revision: 1, Note: "禁止接管"}, access.ErrDenied)
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "review", Revision: 1}, access.ErrConflict)
	for _, note := range []string{"", "   ", "token=hidden", "https://user:psw@host", "Bearer sensitive", strings.Repeat("界", 501)} {
		l.command(t, l.manager, api.ServiceIncidentApply{Action: "note", Revision: 1, Note: note}, access.ErrInvalid)
	}
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "note", Revision: 1, Task: &api.ServiceIncidentTask{Source: "missing", ID: "x"}}, access.ErrDenied)
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "transfer", Revision: 1, Note: "不同范围", OwnerID: other.ID, OwnerRevision: other.Revision}, access.ErrDenied)
	handoff := api.ServiceIncidentApply{Action: "transfer", Revision: 1, OwnerID: recipient.ID, OwnerRevision: c.Candidates[0].Revision}
	l.command(t, l.manager, handoff, access.ErrInvalid)
	handoff.Note = "检查指定节点"
	handoff.OwnerRevision++
	l.command(t, l.manager, handoff, access.ErrDenied)
	handoff.OwnerRevision--
	if err = l.s.Withdraw(l.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	l.command(t, l.manager, handoff, access.ErrDenied)
	grant = l.bind(t, recipient, role, contract.Scope(l.policy.ID))
	c, err = l.cases.Detail(l.manager, l.ref)
	if err != nil || len(c.Candidates) != 1 {
		t.Fatal(c, err)
	}
	handoff.OwnerRevision = c.Candidates[0].Revision
	c = l.command(t, l.manager, handoff, nil)
	if c.Owner != "responder" || c.Revision != 2 || len(c.Candidates) != 0 || len(c.History) != 2 ||
		c.History[0].Previous != "本人" || c.History[0].Note != handoff.Note || !c.CanManage {
		t.Fatal(c)
	}
	c = l.command(t, ctx, api.ServiceIncidentApply{Action: "note", Revision: 2, Note: "已核对"}, nil)
	if c.Owner != "本人" || !c.CanManage || len(c.Candidates) != 0 {
		t.Fatal(c)
	}
	c, err = l.cases.Detail(reader, l.ref)
	if err != nil || c.Owner != "其他成员" || c.CanClaim || c.CanManage || len(c.Candidates) > 0 ||
		c.History[1].Actor != "其他成员" || c.CanHost {
		t.Fatal(c, err)
	}
	l.now = l.now.Add(time.Minute)
	if d := l.probe(t); d.Incidents[0].ID != l.ref.IncidentID || d.Incidents[0].Count != 2 {
		t.Fatal(d)
	}
	l.good = true
	l.now = l.now.Add(time.Minute)
	l.probe(t)
	c, err = l.cases.Detail(ctx, l.ref)
	if err != nil || c.State != "recovered" || c.RecoveredAt != l.now.UnixMilli() || c.Revision != 3 {
		t.Fatal(c, err)
	}
	c = l.command(t, ctx, api.ServiceIncidentApply{Action: "review", Revision: 3, Note: "复盘完成"}, nil)
	if c.State != "reviewed" || c.ReviewedAt == 0 || c.CanManage || c.CanClaim || len(c.History) != 4 {
		t.Fatal(c)
	}
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "note", Revision: 4, Note: "结束后"}, access.ErrConflict)
	if err = l.s.Withdraw(l.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = l.cases.Detail(ctx, l.ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	var count int
	if err = l.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action GLOB 'services.incident.*' AND target=? AND outcome='ok'", l.ref.IncidentID).Scan(&count); err != nil || count != 4 {
		t.Fatal("audit", count, err)
	}
}

func TestServiceIncidentConcurrentClaimAndRetirement(t *testing.T) {
	l := newIncidentLab(t)
	_, other, _ := l.operator(t, "backup", "services.read", "services.manage")
	start, results := make(chan struct{}), make(chan error, 2)
	for _, actor := range []context.Context{l.manager, other} {
		go func() {
			<-start
			_, err := l.cases.Apply(actor, api.ServiceIncidentApply{ServiceIncidentRef: l.ref, Action: "claim"})
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, access.ErrConflict) || b == nil && errors.Is(a, access.ErrConflict)) {
		t.Fatal("claim race", a, b)
	}
	p := l.policy
	p.Addresses = []api.ServiceAddress{{Source: "ssh", Target: "other", Label: "新网关", TimeoutMS: 1000}}
	ticket, err := l.svc.Review(l.manager, api.ServiceReview{Policy: p})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.svc.Apply(l.manager, api.ServiceApply{Policy: p, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	v, err := l.cases.Detail(l.manager, l.ref)
	if err != nil || v.State != "retired" || v.CanClaim || v.CanManage || v.CanHost || v.RecoveredAt != 0 ||
		v.Revision != 1 || len(v.History) != 1 || len(v.Candidates) != 0 {
		t.Fatal(v, err)
	}
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "review", Revision: 1}, access.ErrConflict)
}

func TestServiceIncidentChanges(t *testing.T) {
	l := newIncidentLab(t)
	_, reader, _ := l.operator(t, "reader", "services.read")
	_, auditor, _ := l.operator(t, "auditor", "services.read", "platform.audit")
	q := api.ServiceIncidentQuery{ServiceIncidentRef: l.ref, Minutes: 30, EventAt: l.at}
	if changes, err := l.cases.Changes(auditor, q); err != nil || len(changes.Items) != 1 || changes.Items[0].Kind != "policy" ||
		len(changes.Items[0].Evidence) != 1 || changes.Items[0].Evidence[0].Action != "services.save" {
		t.Fatal(changes, err)
	}
	if changes, err := l.cases.Changes(reader, q); err != nil || len(changes.Items) != 0 {
		t.Fatal(changes, err)
	}
	q.Host = true
	if _, err := l.cases.Changes(reader, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("host", err)
	}
	l.revision++
	if _, err := l.cases.Changes(l.manager, q); !errors.Is(err, access.ErrDenied) {
		t.Fatal("obsolete host pin", err)
	}
	l.revision--
	q.Host = false
	q.Minutes = 11
	if _, err := l.cases.Changes(l.manager, q); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unbounded time", err)
	}
	q.Minutes = 30
	q.EventAt++
	if _, err := l.cases.Changes(l.manager, q); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("foreign event", err)
	}
	q.EventAt = l.at
	allowed := true
	l.cases.Sources["sample"] = monitor.IncidentSource{
		Point: "services.read",
		Lookup: func(_ context.Context, _ *sql.Tx, a access.Subject, id string) (api.ServiceIncidentActivity, error) {
			if a.Member != l.managerID || !allowed || id != "task-28" {
				return api.ServiceIncidentActivity{}, access.ErrDenied
			}
			return api.ServiceIncidentActivity{ServiceIncidentTask: api.ServiceIncidentTask{ID: id}, Name: "私有流程", Actor: a.Member, StartedAt: l.at - 10, FinishedAt: l.at}, nil
		},
		Nearby: func(_ context.Context, _ *sql.Tx, a access.Subject, _ api.ServiceAddress, _ bool, _ int64, _ int64) ([]api.ServiceIncidentActivity, error) {
			if !allowed || a.Member != l.managerID {
				return nil, access.ErrDenied
			}
			var events []api.ServiceIncidentActivity
			for i := 0; i < 29; i++ {
				events = append(events, api.ServiceIncidentActivity{ServiceIncidentTask: api.ServiceIncidentTask{ID: fmt.Sprintf("task-%02d", i)}, Relation: "instance", StartedAt: l.at - 10, FinishedAt: l.at})
			}
			return append(events, api.ServiceIncidentActivity{ServiceIncidentTask: api.ServiceIncidentTask{ID: "elsewhere"}, Relation: "host", StartedAt: l.at},
				api.ServiceIncidentActivity{ServiceIncidentTask: api.ServiceIncidentTask{ID: "old"}, Relation: "instance", StartedAt: l.at - 31*60000}), nil
		},
	}
	l.command(t, l.manager, api.ServiceIncidentApply{Action: "claim"}, nil)
	c := l.command(t, l.manager, api.ServiceIncidentApply{Revision: 1, Action: "note", Task: &api.ServiceIncidentTask{Source: "sample", ID: "task-28"}}, nil)
	if task := c.History[0].Task; task == nil || task.Name != "私有流程" || task.Actor != "本人" {
		t.Fatal("task", task)
	}
	first, err := l.cases.Changes(l.manager, q)
	if err != nil || len(first.Items) != 25 || first.Next == "" || first.Items[0].ID != "task-28" || first.Items[0].Relation != "response" || first.Items[0].At != l.at {
		t.Fatal(first, err)
	}
	q.Cursor = first.Next
	l.now = l.now.Add(time.Minute)
	last, err := l.cases.Changes(l.manager, q)
	if err != nil || len(last.Items) != 4 || last.Next != "" || first.To != last.To || last.Items[0].ID != "task-03" {
		t.Fatal(last, err)
	}
	q.Minutes = 10
	if _, err = l.cases.Changes(l.manager, q); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("cursor widened", err)
	}
	q.Minutes = 30
	q.Cursor = ""
	q.Host = true
	page, err := l.cases.Changes(l.manager, q)
	if err != nil || !slices.ContainsFunc(page.Items, func(v api.ServiceIncidentActivity) bool { return v.ID == "elsewhere" }) {
		q.Cursor = page.Next
		next, e := l.cases.Changes(l.manager, q)
		if err != nil || e != nil || !slices.ContainsFunc(next.Items, func(v api.ServiceIncidentActivity) bool { return v.ID == "elsewhere" }) {
			t.Fatal(err, e, next)
		}
	}
	q.Host, q.Cursor = false, ""
	allowed = false
	for _, ctx := range []context.Context{reader, l.manager} {
		c, err = l.cases.Detail(ctx, l.ref)
		data, _ := json.Marshal(c)
		if err != nil || strings.Contains(string(data), "私有流程") || strings.Contains(string(data), "task-28") {
			t.Fatal(c, err)
		}
		if changes, err := l.cases.Changes(ctx, q); err != nil || len(changes.Items) != 0 {
			t.Fatal("revoked target", changes, err)
		}
	}
}
