//go:build complete

package host

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	aihttp "github.com/Yui100901/matrestra/internal/modules/ai/http"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	"github.com/Yui100901/matrestra/internal/modules/vault"
)

// Use two real project records and an isolated TLS model. No browser response
// is mocked, and neither visiting the shortcut nor previewing calls the model.
func TestAssistantProjectConsole(t *testing.T) {
	if os.Getenv("MATRESTRA_TEST_AI_WEB") != "complete" {
		t.Skip("requires the complete console, Node and Chrome")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	lab := newProjectLab(t, engine.Bundle, vault.Bundle, ai.Bundle)
	first := lab.workspace(t, "LocalAlpha").ProjectID
	second := lab.workspace(t, "LocalBeta").ProjectID
	h := bindAssistant(t, lab.roleLab, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		body := string(raw)
		if err != nil || !strings.Contains(body, "[1] project") || strings.Contains(body, "[2]") {
			t.Error("expected exactly one project citation")
		}
		for _, private := range []string{"LocalAlpha", "LocalBeta", first, second} {
			if strings.Contains(body, private) {
				t.Error("raw project data reached the model")
			}
		}
		assistantReply(w, "已核对本次摘要 [1]。")
	})
	h.Sources = assistantSources(&featurePorts{})
	grant := h.bind(t, h.person, h.create(t, "project-reader", "projects.read"), domain.Whole)
	h.bus.Now = time.Now
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(protected, lab.service)
	aihttp.Mount(protected, h.Service)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-complete"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	server := httptest.NewServer(r)
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/ai-projects.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_AI_PROJECT_URL="+server.URL, "TEST_AI_PROJECT_LOGIN="+operatorProof().Password,
		"TEST_AI_PROJECT_FIRST="+first, "TEST_AI_PROJECT_SECOND="+second)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("project diagnosis: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
	if hits := h.hits.Load(); hits != 3 {
		t.Fatalf("want three explicit model requests, got %d", hits)
	}
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	latest, err := h.Session(h.caller, api.AssistantSessionRef{})
	if err != nil || len(latest.Turns) == 0 {
		t.Fatal("missing project session after withdrawal", err)
	}
	for _, turn := range latest.Turns {
		if turn.State != "restricted" || turn.Text != "" || turn.Question != "" || len(turn.Citations) != 0 {
			t.Fatal("project content survived grant withdrawal")
		}
	}
}
