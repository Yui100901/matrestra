package host

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/engine/domain"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type failBuild struct{ calls atomic.Int32 }

func (*failBuild) Authorize(context.Context, *sql.Tx, graphs.Operation) error { return nil }
func (b *failBuild) Execute(context.Context, graphs.Operation) (domain.Result, error) {
	b.calls.Add(1)
	return domain.Result{Status: "failed"}, nil
}
func (*failBuild) Lookup(context.Context, graphs.Operation) (domain.Result, error) {
	return domain.Result{Status: "review"}, nil
}

type hookLab struct {
	*deliveryLab
	rules  *ruleLab
	worker *work.Worker
	push   api.RepoTrigger
	secret string
	effect *failBuild
}

func hooksFixture(t *testing.T) *hookLab {
	t.Helper()
	h := newDelivery(t, "vault.manage", "vault.use", "delivery.trigger", "engine.create", "engine.read", "engine.edit", "engine.rules", "engine.publish", "engine.run")
	effect := &failBuild{}
	g, err := graphs.WithProviders(h.runtime(), graphs.Provider{Spec: api.StepSpec{Provider: "delivery", Type: "delivery.failure", Version: 1, Title: "演练", Recovery: "manual", Timeout: 5}, Handler: effect})
	if err != nil {
		t.Fatal(err)
	}
	r := &ruleLab{roleLab: h.roleLab, svc: g, operatorCtx: h.actor}
	h.svc.Graph = g
	d := graphSequence(api.GraphNode{ID: "build", Type: "delivery.failure", Version: 1})
	d.Nodes[0].Sources = []string{"WEBHOOK"}
	ref := publishGraph(t, g, h.actor, d)
	v := r.enable(t, api.RuleSpec{GraphID: ref.ID, Version: ref.Version, Entry: "entry", Source: "WEBHOOK", Issuer: "git." + h.set.ProjectID + ".app", MaxAgeSeconds: 300})
	x := &sshLab{roleLab: h.roleLab, secrets: h.secrets, actor: h.actor, user: h.user}
	secret := rand.Text()
	x.changeSecret(t, api.VaultChange{Action: "create", Name: "签名验证", Purpose: "integration"}, secret)
	x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "job", Target: "hook." + h.set.ProjectID + ".app", MemberID: h.user.ID}, "")
	l := &hookLab{deliveryLab: h, rules: r, effect: effect, secret: secret, worker: work.NewWorker(h.bus)}
	l.push = l.bindHook(t, api.RepoTrigger{ProjectID: h.set.ProjectID, Alias: "app", Method: "hook", CredentialID: x.credential.ID, Version: x.credential.Version, Rule: v.RuleRef, Enabled: true})
	g.Register(l.worker)
	h.svc.Register(l.worker)
	l.worker.OnError = func(err error) { t.Error(err) }
	return l
}
func (h *hookLab) bindHook(t *testing.T, v api.RepoTrigger) api.RepoTrigger {
	t.Helper()
	review := api.RepoHookReview{Trigger: v}
	if v.Enabled {
		review.Proof = operatorProof()
	}
	ticket, err := h.svc.HookReview(h.actor, review)
	if err != nil {
		t.Fatal("hook review", err)
	}
	v, err = h.svc.HookApply(h.actor, api.RepoHookApply{Trigger: v, Token: ticket.Token})
	if err != nil {
		t.Fatal("hook apply", err)
	}
	return v
}
func (h *hookLab) send(t *testing.T, id, ref, sha, secret string, status int, reason string) api.HookReply {
	t.Helper()
	r := router(func() bool { return true })
	deliveryhttp.Hooks(r, h.svc)
	raw := []byte(fmt.Sprintf(`{"repository": {"id":97,"full_name":"demo/app"}, "ref":"%s", "after":"%s","ignored":"untrusted body"}`, ref, sha))
	sign := hmac.New(sha256.New, []byte(secret))
	sign.Write(raw)
	req := httptest.NewRequest("POST", "/hooks/gitea/"+h.push.ID, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Gitea-Event", "push")
	req.Header.Set("X-Gitea-Delivery", id)
	req.Header.Set("X-Gitea-Signature", hex.EncodeToString(sign.Sum(nil)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var reply api.HookReply
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || w.Code != status || reply.Decision != reason || reply.Tracking == "" {
		t.Fatal(id, w.Code, reply.Decision, err)
	}
	for _, denied := range []string{h.secret, "untrusted body", h.dir, "SELECT", "stack"} {
		if bytes.Contains(w.Body.Bytes(), []byte(denied)) {
			t.Fatal("unsafe echo")
		}
	}
	return reply
}
func (h *hookLab) receipts(t *testing.T, id string) []api.RepoReceipt {
	t.Helper()
	v, err := h.svc.Hooks(h.actor, api.RepoLookup{ProjectID: h.set.ProjectID, Delivery: id})
	if err != nil {
		t.Fatal(err)
	}
	return v.Receipts
}

func TestGiteaReceiptAndFailure(t *testing.T) {
	h := hooksFixture(t)
	sha := fixtureGit(t, h.dir, "rev-parse", "HEAD")
	ref := "refs/heads/main"
	h.send(t, "invalid", ref, sha, rand.Text(), 403, "signature")
	h.send(t, "skip", "refs/heads/unrelated", sha, h.secret, 200, "ignored")
	h.bus.Limit = 0
	h.send(t, "busy", ref, sha, h.secret, 503, "queue")
	h.bus.Limit = 128
	got := h.send(t, "event-1", ref, sha, h.secret, 202, "accepted")
	if v := h.send(t, "event-1", ref, sha, h.secret, 200, "duplicate"); v.Tracking != got.Tracking {
		t.Fatal("new tracking")
	}
	h.send(t, "event-2", ref, sha, h.secret, 200, "duplicate")
	if v := h.receipts(t, "event-2"); len(v) != 1 || v[0].Tracking != got.Tracking || v[0].Result != "queued" {
		t.Fatal("alias", v)
	}
	h.send(t, "event-1", ref, "0000000000000000000000000000000000000000", h.secret, 409, "conflict")
	for range 3 {
		h.worker.Cycle(t.Context())
	}
	rows := h.receipts(t, got.Tracking)
	if len(rows) != 1 || rows[0].Decision != "accepted" || rows[0].Result != "failed" || rows[0].RunID == "" || rows[0].LockID == "" || h.effect.calls.Load() != 1 {
		t.Fatal("failure projection", rows, h.effect.calls.Load())
	}
	h.send(t, "event-1", ref, sha, h.secret, 200, "duplicate")
	h.worker.Cycle(t.Context())
	if h.effect.calls.Load() != 1 {
		t.Fatal("repeated")
	}
	// The worker has not claimed this accepted push. Stopping the binding
	// first must fence its old revision even if the delivery was valid.
	next := commitSource(t, h.dir, "queued")
	queued := h.send(t, "queued", ref, next, h.secret, 202, "accepted")
	h.push.Enabled = false
	h.push = h.bindHook(t, h.push)
	h.worker.Cycle(t.Context())
	rows = h.receipts(t, queued.Tracking)
	if len(rows) != 1 || rows[0].Result != "inactive" || rows[0].RunID != "" || h.effect.calls.Load() != 1 {
		t.Fatal("paused delivery", rows)
	}
	h.send(t, "paused", ref, sha, h.secret, http.StatusConflict, "paused")
}
func TestGiteaPollAndWithdraw(t *testing.T) {
	h := hooksFixture(t)
	p := h.bindHook(t, api.RepoTrigger{ProjectID: h.set.ProjectID, Alias: "app", Method: "poll", Rule: h.push.Rule, Seconds: 30, Enabled: true})
	poll := func(decision string) {
		ticket, err := h.svc.HookReview(h.actor, api.RepoHookReview{Trigger: p, Action: "poll"})
		if err != nil {
			t.Fatal("review", err)
		}
		in := api.RepoHookRef{ID: p.ID, Revision: p.Revision, Token: ticket.Token}
		v, err := h.svc.Poll(h.actor, in)
		if _, err := h.svc.Poll(h.actor, in); err == nil {
			t.Fatal("poll replay")
		}
		if err != nil || v.Decision != decision {
			t.Fatal(decision, v, err)
		}
	}
	poll("baseline")
	poll("unchanged")
	h.worker.Cycle(t.Context())
	commitSource(t, h.dir, "second")
	h.now = h.now.Add(35 * time.Second)
	for range 4 {
		h.worker.Cycle(t.Context())
	}
	poll("unchanged")
	if h.effect.calls.Load() != 1 {
		t.Fatal("schedule", h.effect.calls.Load())
	}
	commitSource(t, h.dir, "third")
	poll("accepted")
	if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	h.worker.Cycle(t.Context())
	if h.effect.calls.Load() != 1 {
		t.Fatal("withdrawal bypassed")
	}
}

func TestConcurrentHookClaim(t *testing.T) {
	h := hooksFixture(t)
	sha := fixtureGit(t, h.dir, "rev-parse", "HEAD")
	body := []byte(fmt.Sprintf(`{"repository":{"id":97,"full_name":"demo/app"},"ref":"refs/heads/main","after":"%s"}`, sha))
	mac := hmac.New(sha256.New, []byte(h.secret))
	mac.Write(body)
	in := ship.Push{ID: h.push.ID, Event: "push", Delivery: "one-event", Body: body, Signature: hex.EncodeToString(mac.Sum(nil))}
	var wg sync.WaitGroup
	results := make([]api.HookReply, 3)
	for i := range results {
		wg.Go(func() { results[i] = h.svc.Receive(t.Context(), in) })
	}
	wg.Wait()
	count := 0
	for _, v := range results {
		if v.Tracking != results[0].Tracking {
			t.Fatal("duplicate identity", results)
		}
		if v.Decision == "accepted" {
			count++
		} else if v.Decision != "duplicate" {
			t.Fatal(v.Decision)
		}
	}
	if count != 1 {
		t.Fatal("queue admissions", count)
	}
	for range 4 {
		h.worker.Cycle(t.Context())
	}
	if h.effect.calls.Load() != 1 {
		t.Fatal("side effects", h.effect.calls.Load())
	}
	in.Body = append(in.Body, ' ')
	if v := h.svc.Receive(t.Context(), in); v.Decision != "signature" {
		t.Fatal("accepted modified raw body", v.Decision)
	}
}
