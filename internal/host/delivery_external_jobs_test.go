package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type externalLab struct {
	*projectLab
	svc     *ship.Service
	actor   context.Context
	grant   api.Binding
	service api.ProjectService
	scope   api.ExternalJobScope
	public  http.Handler
}

func externalFixture(t *testing.T) *externalLab {
	t.Helper()
	h := newProjectLab(t, nodes.Bundle, vault.Bundle, ssh.Bundle, engine.Bundle, delivery.Bundle, notifications.Bundle)
	// Leave the timer a full minute before the first scheduled tick.
	h.now = h.now.Truncate(time.Minute).Add(time.Minute)
	project := h.changeProject(t, api.ProjectChange{Action: "create", Name: "External"}).ID
	_, actor, grant := h.operator(t, "reporting", "projects.read", "delivery.read", "delivery.artifacts", "delivery.targets", "notifications.receive")
	svc := &ship.Service{Runtime: h.runtime(), Project: projectapp.Workspace}
	v, err := svc.ApplyProjectService(actor, api.ProjectServiceChange{ProjectService: api.ProjectService{
		ProjectID: project, Name: "Report service", Service: "report", Addresses: []api.ProjectServiceAddress{{Name: "Status", URL: "https://report.example.test/ready"}}}})
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	deliveryhttp.Hooks(r, svc)
	return &externalLab{projectLab: h, svc: svc, actor: actor, grant: grant, service: v, public: httpx.Secure(r),
		scope: api.ExternalJobScope{ProjectID: project, Service: v.Service, ServiceRevision: v.Revision}}
}

func (h *externalLab) apply(t *testing.T, c api.ExternalJobChange) api.ExternalJobResult {
	t.Helper()
	review, err := h.svc.ExternalJobReview(h.actor, c)
	if err != nil {
		t.Fatal(c.Action, "review", err)
	}
	if _, err = h.svc.ExternalJobApply(h.actor, api.ExternalJobApply{Change: c}); err == nil {
		t.Fatal("accepted unreviewed", c.Action)
	}
	out, err := h.svc.ExternalJobApply(h.actor, api.ExternalJobApply{Change: c, Token: review.Token})
	if err != nil {
		t.Fatal(c.Action, err)
	}
	if (c.Action == "rotate" || c.Action == "create") != (len(out.Token) == 43) {
		t.Fatal("wrong credential response", c.Action)
	}
	return out
}

func (h *externalLab) createJob(t *testing.T, grace int) api.ExternalJobResult {
	t.Helper()
	c := api.ExternalJobChange{Action: "create", ExternalJobRef: api.ExternalJobRef{ExternalJobScope: h.scope}, Name: "Nightly export", Cron: "* * * * *", TimeZone: "Asia/Shanghai", GraceMinutes: grace, Subscribe: true, RequestID: "9dcf8f43-073a-4f6b-820c-2a2d577c5570"}
	out := h.apply(t, c)
	if _, err := h.svc.ExternalJobReview(h.actor, c); !errors.Is(err, access.ErrConflict) {
		t.Fatal("lost response replay", err)
	}
	return out
}

func (h *externalLab) change(t *testing.T, j api.ExternalJob, action string) api.ExternalJobResult {
	t.Helper()
	return h.apply(t, api.ExternalJobChange{Action: action, ExternalJobRef: j.ExternalJobRef})
}

func (h *externalLab) post(t *testing.T, id, key, body string, want int, extra ...string) ship.ExternalReportReply {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/hooks/external-jobs/"+id+"/report", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Matrestra-Job-Token", key)
	for _, token := range extra {
		req.Header.Add("X-Matrestra-Job-Token", token)
	}
	w := httptest.NewRecorder()
	h.public.ServeHTTP(w, req)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("report returned %d, want %d", w.Code, want)
	}
	if len(key) == 43 && strings.Contains(w.Body.String(), key) {
		t.Fatal("echoed credential")
	}
	var out ship.ExternalReportReply
	if want == 201 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.ID == "" {
			t.Fatal("report reply", err)
		}
	}
	return out
}

func (h *externalLab) history(t *testing.T, j api.ExternalJob) api.ExternalJobHistory {
	t.Helper()
	out, err := h.svc.ExternalJobHistory(h.actor, j.ExternalJobRef)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (h *externalLab) tick(t *testing.T, at int64) {
	t.Helper()
	w := work.NewWorker(h.bus)
	h.svc.Register(w)
	w.OnError = func(err error) { t.Fatal(err, errors.Unwrap(err)) }
	// The first cycle installs timers. Later cycles observe their due times.
	w.Cycle(t.Context())
	h.now = time.UnixMilli(at)
	for range 3 {
		w.Cycle(t.Context())
	}
}

func TestDeliveryExternalCyclesAndAssignments(t *testing.T) {
	h := externalFixture(t)
	draft := api.ExternalJobDraft{ExternalJobScope: h.scope, Cron: "* * * * *", TimeZone: "Asia/Shanghai", GraceMinutes: 2}
	preview, err := h.svc.ExternalJobPreview(h.actor, draft)
	if err != nil || len(preview.Slots) != 3 || preview.Slots[2]-preview.Slots[0] != 120000 {
		t.Fatal(preview, err)
	}
	for _, bad := range []api.ExternalJobDraft{
		{ExternalJobScope: h.scope, Cron: "@daily", TimeZone: "UTC"},
		{ExternalJobScope: h.scope, Cron: draft.Cron, TimeZone: "Local"},
		{ExternalJobScope: h.scope, Cron: draft.Cron, TimeZone: "UTC", GraceMinutes: 10081},
	} {
		if _, err = h.svc.ExternalJobPreview(h.actor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("invalid calendar", err)
		}
	}
	out := h.createJob(t, 2)
	j := out.Job
	if !j.Enabled || !j.HasToken || !j.Subscribed || j.NextDue != preview.Slots[0] {
		t.Fatal(j)
	}
	h.tick(t, j.NextDue+60000)
	history := h.history(t, j)
	if len(history.Cycles) != 2 || history.Cycles[0].State != "waiting" {
		t.Fatal(history.Cycles)
	}
	body := `{"result":"SUCCESS","runId":"ambiguous"}`
	missing := h.post(t, j.ID, out.Token, body, 201)
	if missing.PlannedAt != 0 {
		t.Fatal("overlapping cycles chosen automatically")
	}
	assign := api.ExternalJobChange{Action: "assign", ExternalJobRef: j.ExternalJobRef, PlannedAt: j.NextDue + 60000, ReceiptID: missing.ID}
	h.apply(t, assign)
	replayed := h.post(t, j.ID, out.Token, body, 201)
	if replayed.ID != missing.ID || replayed.PlannedAt != assign.PlannedAt {
		t.Fatal("assignment not preserved on replay")
	}
	h.post(t, j.ID, out.Token, `{"result":"FAILED","runId":"ambiguous"}`, 409)
	h.tick(t, j.NextDue+120000)
	history = h.history(t, j)
	if len(history.Cycles) != 3 || history.Cycles[2].State != "missed" || history.Cycles[1].State != "success" || history.Cycles[2].AbnormalAt != j.NextDue+120000 {
		t.Fatal("deadline", history.Cycles)
	}
	planned := fmt.Sprintf(`{"result":"SUCCESS","runId":"fix","plannedAt":%d}`, j.NextDue)
	fix := h.post(t, j.ID, out.Token, planned, 201)
	if fix.PlannedAt != j.NextDue || h.post(t, j.ID, out.Token, planned, 201).ID != fix.ID {
		t.Fatal("explicit cycle replay")
	}
	h.post(t, j.ID, out.Token, fmt.Sprintf(`{"result":"FAILED","plannedAt":%d}`, j.NextDue), 201)
	history = h.history(t, j)
	if history.Cycles[2].State != "recovered" || history.Cycles[2].RecoveredAt == 0 || len(history.Receipts) != 3 {
		t.Fatal("late recovery", history)
	}
	page, err := h.svc.ExternalJobs(h.actor, h.scope)
	if err != nil || len(page.Notices) != 2 || page.Notices[0].Kind != "recovered" || page.Notices[1].Kind != "missed" {
		t.Fatal(page, err)
	}
	early := h.post(t, j.ID, out.Token, fmt.Sprintf(`{"result":"FAILED","plannedAt":%d}`, j.NextDue+1), 201)
	if early.PlannedAt != 0 {
		t.Fatal("off-grid receipt matched")
	}
	assign.ReceiptID = early.ID
	if _, err = h.svc.ExternalJobReview(h.actor, assign); !errors.Is(err, access.ErrConflict) {
		t.Fatal("explicit plan silently remapped", err)
	}
}

func TestDeliveryExternalResumeSkipsPausedCycle(t *testing.T) {
	h := externalFixture(t)
	j := h.createJob(t, 2).Job
	h.tick(t, j.NextDue)
	paused := h.change(t, j, "pause")
	resumed := h.change(t, paused.Job, "resume")
	if !resumed.Job.Enabled || resumed.Job.Status != "waiting" || resumed.Job.NextDue != j.NextDue+60000 {
		t.Fatal(resumed.Job)
	}
	history := h.history(t, resumed.Job)
	if len(history.Cycles) != 1 || history.Cycles[0].State != "paused" {
		t.Fatal(history.Cycles)
	}
}

func TestDeliveryExternalCredentials(t *testing.T) {
	h := externalFixture(t)
	out := h.createJob(t, 5)
	j := out.Job
	body := `{"result":"SUCCESS","runId":"one","summary":"password=test-only"}`
	h.post(t, "unknown", out.Token, body, 401)
	h.post(t, j.ID, strings.Repeat("x", 43), body, 401)
	h.post(t, j.ID, out.Token, body, 401, out.Token)
	h.post(t, j.ID, out.Token, strings.Repeat(" ", 8193), 413)
	for _, v := range []string{`{}`, `{"result":"unknown"}`, `{"result":"FAILED","runId":""}`, `{"result":"SUCCESS","plannedAt":-1}`, `{"result":"SUCCESS","command":"hidden"}`} {
		h.post(t, j.ID, out.Token, v, 400)
	}
	first := h.post(t, j.ID, out.Token, body, 201)
	if first.PlannedAt != j.NextDue {
		t.Fatal("first early receipt")
	}
	history := h.history(t, j)
	if len(history.Receipts) != 1 || history.Receipts[0].Summary != "[已脱敏]" {
		t.Fatal("summary redaction")
	}
	rotated := h.change(t, j, "rotate")
	if rotated.Token == out.Token {
		t.Fatal("token did not rotate")
	}
	h.post(t, j.ID, out.Token, body, 401)
	if _, err := h.svc.ReceiveExternal(t.Context(), j.ID, out.Token, ship.ExternalReport{Result: "SUCCESS"}); !errors.Is(err, access.ErrSession) {
		t.Fatal("transaction accepted old token", err)
	}
	if h.post(t, j.ID, rotated.Token, body, 201).ID != first.ID {
		t.Fatal("rotation lost receipt")
	}
	paused := h.change(t, rotated.Job, "pause")
	h.post(t, j.ID, rotated.Token, `{"result":"SUCCESS","runId":"paused"}`, 409)
	h.now = h.now.Add(10 * time.Minute)
	resumed := h.change(t, paused.Job, "resume")
	if resumed.Job.NextDue <= h.now.UnixMilli() || len(h.history(t, resumed.Job).Cycles) != 1 {
		t.Fatal("paused time accrued work")
	}
	revoked := h.change(t, resumed.Job, "revoke")
	if revoked.Job.HasToken || !revoked.Job.Enabled {
		t.Fatal("revocation changed monitoring")
	}
	h.post(t, j.ID, rotated.Token, body, 401)
	newKey := h.change(t, revoked.Job, "rotate")
	h.activate(t, "delivery", false)
	h.activate(t, "delivery", true)
	h.post(t, j.ID, newKey.Token, body, 401)
	page, err := h.svc.ExternalJobs(h.actor, h.scope)
	if err != nil || len(page.Items) != 1 || page.Items[0].HasToken || page.Items[0].Enabled {
		t.Fatal("disable resumed credentials", page, err)
	}
	fresh := h.change(t, page.Items[0], "rotate")
	h.change(t, fresh.Job, "resume")
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error { return delivery.Bundle.BeforeResume(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	h.post(t, j.ID, fresh.Token, body, 401)
	page, err = h.svc.ExternalJobs(h.actor, h.scope)
	if err != nil || page.Items[0].Enabled || page.Items[0].HasToken {
		t.Fatal("restore resumed credentials", page, err)
	}
}

func TestDeliveryExternalScopeAndRetirement(t *testing.T) {
	h := externalFixture(t)
	out := h.createJob(t, 0)
	j := out.Job
	member, actor := h.account(t, "subscriber")
	grant := h.bind(t, member, h.create(t, "Read external status", "projects.read", "delivery.read", "delivery.artifacts"), projects.Scope(j.ProjectID))
	if _, err := h.svc.ExternalJobReview(actor, api.ExternalJobChange{Action: "rotate", ExternalJobRef: j.ExternalJobRef}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader rotated", err)
	}
	if _, err := h.svc.ExternalJobSubscribe(actor, api.ExternalJobSubscription{ExternalJobRef: j.ExternalJobRef, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	h.tick(t, j.NextDue)
	page, err := h.svc.ExternalJobs(actor, h.scope)
	if err != nil || page.CanManage || len(page.Notices) != 1 || page.Notices[0].Kind != "missed" {
		t.Fatal(page, err)
	}
	location := api.ServiceAddress{Target: h.service.Addresses[0].URL, Source: "https"}
	if err = h.s.Run(actor, "fixture", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		items, err := h.svc.ExternalChanges(ctx, tx, a, location, false, j.NextDue-1, j.NextDue+1)
		if err != nil || len(items) != 1 || items[0].Status != "missed" || items[0].Object != j.ProjectID || items[0].Service != j.Service {
			t.Fatal(items, err)
		}
		location.Target += "/"
		items, err = h.svc.ExternalChanges(ctx, tx, a, location, true, j.NextDue-1, j.NextDue+1)
		if len(items) != 0 {
			t.Fatal("loose address match")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.ExternalJobs(actor, h.scope); !errors.Is(err, access.ErrDenied) {
		t.Fatal("lost scope", err)
	}
	h.post(t, j.ID, out.Token, fmt.Sprintf(`{"result":"SUCCESS","plannedAt":%d}`, j.NextDue), 201)
	var notices int
	if err = h.db.Read().QueryRow("SELECT count(*) FROM delivery_external_notices WHERE job_id=? AND member_id=?", j.ID, member.ID).Scan(&notices); err != nil || notices != 1 {
		t.Fatal("recipient no longer permitted", notices, err)
	}
	h.service.Remove = true
	if _, err = h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: h.service}); err != nil {
		t.Fatal(err)
	}
	h.service.Remove, h.service.Revision = false, 0
	created, err := h.svc.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: h.service})
	if err != nil {
		t.Fatal(err)
	}
	h.scope.ServiceRevision = created.Revision
	h.post(t, j.ID, out.Token, `{"result":"SUCCESS"}`, 401)
	if page, err = h.svc.ExternalJobs(h.actor, h.scope); err != nil || len(page.Items) != 0 || len(page.Notices) != 0 {
		t.Fatal("reused service inherited jobs", page, err)
	}
}
