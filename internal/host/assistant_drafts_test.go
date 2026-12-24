package host

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	"github.com/Yui100901/matrestra/internal/modules/ai/agent"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/ai/draft"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func draftQuestion(g api.GraphSummary, method string) api.AssistantAsk {
	return api.AssistantAsk{RequestID: rand.Text(), Mode: "draft", Question: "并行等待，汇合后结束", Plan: &api.AssistantPlan{Method: method, GraphID: g.ID, GraphRevision: g.Revision}}
}

func TestAssistantTemplate(t *testing.T) {
	h := featureFixture(t, vault.Bundle, engine.Bundle, ai.Bundle)
	_, manager, _ := h.operator(t, "designer", "engine.read", "engine.create", "engine.edit", "ai.use")
	_, viewer, _ := h.operator(t, "viewer", "engine.read", "ai.use")
	graphs := graphService(t, h)
	s := &assistant.Service{Runtime: h.runtime(), Graphs: graphs}
	anon := draftQuestion(api.GraphSummary{}, "template")
	if _, err := s.Ask(viewer, anon); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
	preview, err := s.Ask(manager, anon)
	if err != nil || preview.State != "draft_ready" || preview.Suggestion == nil || len(preview.Suggestion.Branches) != 4 || len(preview.Attempts) != 0 {
		t.Fatal(preview, err)
	}
	if graphs, err := graphs.List(manager); err != nil || len(graphs) != 0 {
		t.Fatal("preview persisted", err)
	}
	saved, err := graphs.Save(manager, api.SaveGraph{Name: "draft", Draft: graphExample()})
	if err != nil {
		t.Fatal(err)
	}
	bound := draftQuestion(saved, "template")
	out, err := s.Ask(viewer, bound)
	if err != nil || out.Suggestion == nil || !out.Suggestion.Valid || out.Suggestion.Grants[0].State != "missing" {
		t.Fatal(out, err)
	}
	bad := draftQuestion(saved, "template")
	bad.Question = "只部署主产物"
	rejected, err := s.Ask(manager, bad)
	if err != nil || rejected.State != "draft_blocked" || len(rejected.Suggestion.Issues) == 0 {
		t.Fatal(rejected, err)
	}
	if _, err := graphs.Save(manager, api.SaveGraph{ID: saved.ID, Revision: saved.Revision, Name: "new", Draft: graphExample()}); err != nil {
		t.Fatal(err)
	}
	if old, err := s.Ask(viewer, bound); err != nil || old.State != "restricted" || old.Suggestion != nil {
		t.Fatal(old, err)
	}
	bound.RequestID = rand.Text()
	if _, err = s.Ask(viewer, bound); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale target", err)
	}
}

func TestAssistantDraftProposals(t *testing.T) {
	var calls atomic.Int32
	var private atomic.Value
	h := bindAssistant(t, featureFixture(t, vault.Bundle, engine.Bundle, ai.Bundle), func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(raw, &body) != nil || len(body.Messages) != 2 {
			t.Error("bad model request")
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		user := body.Messages[1].Content
		if strings.Contains(user, private.Load().(string)) || strings.Contains(user, "private_graph") || !strings.Contains(user, "engine.wait") || strings.Contains(user, "delivery.shell") || strings.Contains(user, "seed") != (n == 2) {
			t.Error("unexpected model context", n)
		}
		d := draft.Template(draft.Infer("并行等待"))
		if n == 3 {
			d.Nodes[0].Sources = []string{"WEBHOOK"}
		}
		b, _ := json.Marshal(d)
		if n == 4 {
			b = []byte(`{"nodes":[],"edges":[],"execute":true}`)
		}
		assistantReply(w, string(b))
	}, "engine.read", "engine.create", "engine.edit")
	graphs := graphService(t, h.roleLab)
	h.Graphs = graphs
	if path := os.Getenv("MATRESTRA_TEST_AGENT"); path != "" {
		h.Driver = agent.New("", path)
	}
	saved, err := graphs.Save(h.caller, api.SaveGraph{Name: "private_graph", Draft: graphExample()})
	if err != nil {
		t.Fatal(err)
	}
	private.Store(saved.ID)
	for i, method := range []string{"model", "combined", "model", "model"} {
		in := draftQuestion(saved, method)
		out, err := h.Ask(h.caller, in)
		if err != nil || out.State != []string{"draft_ready", "draft_ready", "draft_blocked", "model_invalid"}[i] {
			t.Fatal(i, out, err)
		}
		if i < 2 && (out.Suggestion == nil || !out.Suggestion.Valid) {
			t.Fatal(out)
		}
		if i == 3 && out.Suggestion != nil {
			t.Fatal("invalid response retained")
		}
	}
	if calls.Load() != 4 {
		t.Fatal(calls.Load())
	}
	current, err := graphs.Detail(h.caller, api.GraphRef{ID: saved.ID})
	if err != nil || current.Latest != 0 || current.Revision != 1 || len(current.Versions) != 0 {
		t.Fatal("preview wrote graph")
	}
	runs, err := graphs.History(h.caller, api.GraphRef{ID: saved.ID})
	if err != nil || len(runs) != 0 {
		t.Fatal("preview started runtime", err)
	}
}
