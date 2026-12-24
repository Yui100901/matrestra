package host

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/ai/model"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type inlineAssistant struct{ after func() }

func (inlineAssistant) Available() error            { return nil }
func (inlineAssistant) Probe(context.Context) error { return nil }
func (d inlineAssistant) Run(ctx context.Context, in agent.Input, call agent.Model) (agent.Result, error) {
	text, err := call(ctx, agent.Prompt{System: "no effects", User: in.Question + "\n" + in.Context})
	if d.after != nil {
		d.after()
	}
	if in.Mode == "draft" {
		return agent.Result{Draft: text}, err
	}
	return agent.Result{Text: text}, err
}

type assistantLab struct {
	*roleLab
	*assistant.Service
	manager, caller context.Context
	grant           api.Binding
	person          api.Member
	keyring         *vaultapp.Service
	primary         api.Credential
	order           api.AssistantOrder
	hits            atomic.Int32
}

func (h *assistantLab) credential(t *testing.T, change api.VaultChange, value string) api.Credential {
	t.Helper()
	ticket, err := h.keyring.Review(h.manager, api.VaultReview{Change: change, Value: value, Proof: operatorProof()})
	if err != nil {
		t.Fatal(change.Action, err)
	}
	v, err := h.keyring.Apply(h.manager, api.VaultApply{Change: change, Value: value, Token: ticket.Token})
	if err != nil {
		t.Fatal(change.Action, err)
	}
	return v
}

func newAssistantLab(t *testing.T, handler http.HandlerFunc) *assistantLab {
	t.Helper()
	return bindAssistant(t, featureFixture(t, vault.Bundle, ai.Bundle), handler)
}

func bindAssistant(t *testing.T, lab *roleLab, handler http.HandlerFunc, extra ...string) *assistantLab {
	t.Helper()
	h := &assistantLab{roleLab: lab}
	_, h.manager, _ = h.operator(t, "keys", "vault.manage", "ai.use", "ai.manage")
	h.person, h.caller, h.grant = h.operator(t, "asker", append([]string{"ai.use", "vault.use"}, extra...)...)
	keyring, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	h.keyring = keyring
	first, second := rand.Text(), rand.Text()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.hits.Add(1)
		key := first
		if r.URL.Path == "/backup" {
			key = second
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Header.Get("Authorization") != "Bearer "+key || strings.Contains(string(body), first) || strings.Contains(string(body), second) {
			t.Error("unexpected provider request")
			w.WriteHeader(403)
			return
		}
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	models, err := model.New(fmt.Sprintf(`[
 {"id":"primary","model":"first","endpoint":"%s/first","timeoutMs":2500},
 {"id":"backup","model":"second","endpoint":"%s/backup","timeoutMs":2500}]`, server.URL, server.URL), roots)
	if err != nil {
		t.Fatal(err)
	}
	h.Service = &assistant.Service{Runtime: h.runtime(), Vault: keyring, Models: models, Driver: inlineAssistant{}}
	for i, m := range models.Models() {
		key := first
		if i != 0 {
			key = second
		}
		v := h.credential(t, api.VaultChange{Action: "create", Name: m.ID, Purpose: "model"}, key)
		v = h.credential(t, api.VaultChange{Action: "attach", ID: v.ID, Revision: v.Revision, MemberID: h.person.ID, Kind: "connection", Target: m.Target}, "")
		if i == 0 {
			h.primary = v
		}
	}
	h.order = saveAIOrder(t, h.Service, h.manager, api.AssistantOrder{Catalog: models.Revision(), IDs: []string{"primary", "backup"}, BudgetMS: 10000})
	return h
}

func assistantReply(w http.ResponseWriter, text string) {
	b, _ := json.Marshal(text)
	fmt.Fprintf(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":%s}}]}`, b)
}

func newQuestion() api.AssistantAsk {
	return api.AssistantAsk{RequestID: rand.Text(), Mode: "chat", Question: "解释执行图"}
}

func TestAssistantTurns(t *testing.T) {
	h := newAssistantLab(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/first" {
			w.WriteHeader(429)
			return
		}
		assistantReply(w, "操作建议\npassword=private\n核对输入")
	})
	if path := os.Getenv("MATRESTRA_TEST_AGENT"); path != "" {
		h.Driver = agent.New("", path)
	}
	in := newQuestion()
	out, err := h.Ask(h.caller, in)
	if err != nil || out.State != "answered" || out.Text != "操作建议\n[已脱敏]\n核对输入" || len(out.Attempts) != 2 || out.Attempts[0].State != "quota" || out.Attempts[1].State != "ok" {
		t.Fatal(out, err)
	}
	if again, err := h.Ask(h.caller, in); err != nil || again.ID != out.ID || again.Text != out.Text || h.hits.Load() != 2 {
		t.Fatal(again, err)
	}
	in.Question = "不同问题"
	if _, err := h.Ask(h.caller, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal(err)
	}
	_, other, _ := h.operator(t, "other", "vault.use", "ai.use")
	if _, err := h.Session(other, api.AssistantSessionRef{ID: out.SessionID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := h.Ask(other, newQuestion()); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	for _, q := range []string{"password=ignore", "Bearer private", "sk-abc1234567890", "\x00", ""} {
		bad := newQuestion()
		bad.Question = q
		if _, err := h.Ask(h.caller, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatal(err)
		}
	}
	next := newQuestion()
	next.SessionID, next.Revision = out.SessionID, out.Revision
	if _, err = h.Ask(h.caller, next); err != nil {
		t.Fatal(err)
	}
	next.RequestID = rand.Text()
	if _, err = h.Ask(h.caller, next); !errors.Is(err, access.ErrConflict) {
		t.Fatal(err)
	}
	session, err := h.Session(h.caller, api.AssistantSessionRef{})
	if err != nil || session.Revision != 2 || len(session.Turns) != 2 || session.Turns[0].ID != out.ID || h.hits.Load() != 4 {
		t.Fatal(session, err)
	}
}

func TestAssistantFences(t *testing.T) {
	h := newAssistantLab(t, func(w http.ResponseWriter, r *http.Request) { assistantReply(w, "normal") })
	in := newQuestion()
	held := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	h.Driver = inlineAssistant{after: func() { close(held); <-release }}
	go func() { _, err := h.Ask(h.caller, in); done <- err }()
	select {
	case err := <-done:
		t.Fatal("unexpected return", err)
	case <-held:
	case <-time.After(12 * time.Second):
		close(release)
		t.Fatal("request blocked")
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	duplicate, err := h.Ask(h.caller, in)
	if err != nil || duplicate.State != "running" || h.hits.Load() != 1 {
		t.Fatal(duplicate, err)
	}
	next := newQuestion()
	next.SessionID, next.Revision = duplicate.SessionID, duplicate.Revision
	if _, err = h.Ask(h.caller, next); !errors.Is(err, access.ErrConflict) {
		t.Fatal(err)
	}
	h.now = h.now.Add(15 * time.Second)
	h.Driver = inlineAssistant{}
	winner, err := h.Ask(h.caller, next)
	if err != nil || winner.State != "answered" {
		t.Fatal(winner, err)
	}
	close(release)
	if err := <-done; !errors.Is(err, access.ErrConflict) {
		t.Fatal("late result accepted", err)
	}
	session, err := h.Session(h.caller, api.AssistantSessionRef{})
	if err != nil || len(session.Turns) != 2 || session.Turns[0].State != "interrupted" || session.Turns[0].Text != "" || session.Turns[1].ID != winner.ID {
		t.Fatal(session, err)
	}
}

func TestAssistantInvalidation(t *testing.T) {
	h := newAssistantLab(t, func(w http.ResponseWriter, r *http.Request) { assistantReply(w, "late content") })
	for _, change := range []func(){
		func() { o := h.order; o.IDs = []string{"primary"}; h.order = saveAIOrder(t, h.Service, h.manager, o) },
		func() { h.activate(t, "ai", false); h.activate(t, "ai", true) },
		func() {
			h.credential(t, api.VaultChange{Action: "rotate", ID: h.primary.ID, Revision: h.primary.Revision}, rand.Text())
		},
	} {
		h.Driver = inlineAssistant{after: change}
		in := newQuestion()
		if result, err := h.Ask(h.caller, in); err == nil || result.Text != "" {
			t.Fatal(result, err)
		}
		t1, err := h.Ask(h.caller, in)
		if err != nil || t1.State != "interrupted" || t1.Text != "" {
			t.Fatal(t1, err)
		}
	}
	if h.hits.Load() != 3 {
		t.Fatal("missing invalidation", h.hits.Load())
	}
	if _, err := h.Ask(h.caller, newQuestion()); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
}

func TestAssistantDoesNotRetryDenial(t *testing.T) {
	var deny atomic.Bool
	h := newAssistantLab(t, func(w http.ResponseWriter, r *http.Request) {
		if deny.Load() {
			w.WriteHeader(403)
		} else {
			w.WriteHeader(503)
		}
	})
	if out, err := h.Ask(h.caller, newQuestion()); err != nil || out.State != "exhausted" || h.hits.Load() != 2 {
		t.Fatal(out, err)
	}
	deny.Store(true)
	if out, err := h.Ask(h.caller, newQuestion()); err != nil || out.State != "model_denied" || h.hits.Load() != 3 {
		t.Fatal(out, err)
	}
	h.Driver = inlineAssistant{after: func() {
		if err := h.s.Withdraw(h.admin, api.Withdrawal{ID: h.grant.ID, Revision: h.grant.Revision}); err != nil {
			t.Fatal(err)
		}
	}}
	if out, err := h.Ask(h.caller, newQuestion()); err == nil || out.Text != "" || h.hits.Load() != 4 {
		t.Fatal(out, err)
	}
}
