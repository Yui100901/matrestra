//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	iamapp "github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/services"
	service "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAssistantDiagnostics(t *testing.T) {
	lab := newProjectLab(t, nodes.Bundle, services.Bundle, logs.Bundle, engine.Bundle, vault.Bundle, ai.Bundle)
	project := lab.workspace(t, "PrivateWorkspace")
	h := bindAssistant(t, lab.roleLab, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(raw), "[1] project") || !strings.Contains(string(raw), "[4] log") {
			t.Error("missing citations")
		}
		for _, secret := range []string{"PrivateWorkspace", "SensitiveNode", "node.test", "private-token", "2001:db8", project.ProjectID} {
			if strings.Contains(string(raw), secret) {
				t.Error("raw resource leaked")
			}
		}
		assistantReply(w, "请核对运行 [3] 和日志 [4]。")
	}, "projects.read", "nodes.read", "engine.read", "services.read")
	logRole := h.create(t, "logViewer", "logs.read")
	logGrant := h.bind(t, h.person, logRole, domain.Whole)
	_, owner, _ := h.operator(t, "owner1", "services.read", "logs.read", "logs.create", "logs.collect", "nodes.types", "nodes.define", "nodes.create", "nodes.read", "catalog.read", "engine.create", "engine.edit", "engine.read", "engine.publish", "engine.run")
	inventory := nodeService(h.roleLab)
	node := addNode(t, inventory, owner, nodeType(t, inventory, owner, "demo"), "SensitiveNode")
	graphs := graphService(t, h.roleLab)
	g := publishGraph(t, graphs, owner, graphExample())
	run, err := graphs.Start(owner, api.StartGraph{GraphRef: g, Entry: "start", Key: rand.Text(), Inputs: []api.GraphValue{{Name: "n", Value: "3"}}})
	if err != nil {
		t.Fatal(err)
	}
	events := &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"service": stream.Stored(h.runtime(), "services",
		func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
			return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
		},
		func(_ context.Context, _ *sql.Tx, _, _ string, _ contract.Cursor) (contract.Batch, error) {
			return contract.Batch{Lines: []contract.Entry{{At: 100, Text: "error private-token"}, {At: 101, Text: "normal"}}}, nil
		})}}
	source := api.LogSource{Name: "watch", Kind: "service", Target: "example", Enabled: true}
	ticket, err := events.Review(owner, api.LogReview{Source: source, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	source, err = events.Apply(owner, api.LogApply{Source: source, Token: ticket.Token})
	if err != nil {
		t.Fatal(err)
	}
	h.Sources = assistantSources(&featurePorts{engine: graphs, logs: events})
	refs := []api.AssistantSource{{Kind: "project", ID: project.ProjectID}, {Kind: "node", ID: node.ID}, {Kind: "run", ID: run.ID}, {Kind: "log", ID: source.ID}}
	request := api.AssistantSources{Sources: refs}
	preview, err := h.ContextPreview(h.caller, request)
	if err != nil || len(preview.Citations) != 4 || preview.Revision == "" || !strings.Contains(preview.Citations[3].Summary, "标记 1 条") {
		t.Fatal(preview, err)
	}
	if raw, _ := json.Marshal(preview); strings.Contains(string(raw), "private-token") {
		t.Fatal("log content")
	}
	_, other, _ := h.operator(t, "denied", "ai.use", "logs.read")
	if _, err = h.ContextPreview(other, api.AssistantSources{Sources: refs[3:]}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("underlying permission", err)
	}
	if _, err = h.ContextPreview(h.caller, api.AssistantSources{Sources: []api.AssistantSource{{Kind: "node", ID: rand.Text()}}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign resource", err)
	}
	in := newQuestion()
	in.Mode, in.Sources, in.ContextRevision = "diagnosis", refs, preview.Revision
	out, err := h.Ask(h.caller, in)
	if err != nil || out.State != "answered" || len(out.Citations) != 4 {
		t.Fatal(out, err)
	}
	next := in
	next.RequestID = rand.Text()
	next.ContextRevision = strings.Repeat("0", 64)
	if _, err = h.Ask(h.caller, next); !errors.Is(err, access.ErrConflict) {
		t.Fatal("forged context", err)
	}
	if err = h.s.Withdraw(h.admin, withdraw(logGrant)); err != nil {
		t.Fatal(err)
	}
	hidden, err := h.Session(h.caller, api.AssistantSessionRef{ID: out.SessionID})
	if err != nil || len(hidden.Turns) != 1 || hidden.Turns[0].Text != "" || hidden.Turns[0].State != "restricted" {
		t.Fatal("lost grant", hidden, err)
	}
	h.bind(t, h.person, logRole, domain.Whole)
	h.activate(t, "logs", false)
	old, err := h.Ask(h.caller, in)
	if err != nil || old.State != "restricted" || old.Text != "" || len(old.Citations) > 0 {
		t.Fatal(old, err)
	}
	if ctx, err := h.ContextPreview(h.caller, request); err != nil || ctx.Revision != "" || ctx.Citations[3].State != "unavailable" {
		t.Fatal(ctx, err)
	}
	h.activate(t, "logs", true)
	next.ContextRevision = preview.Revision
	if _, err = h.Ask(h.caller, next); !errors.Is(err, access.ErrConflict) || h.hits.Load() != 1 {
		t.Fatal("stale context", err)
	}
	// A second space has broad read permissions of its own. The first
	// space's object ids and sessions must still be unusable there.
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := h.s.Switch(h.admin, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	otherSpace := iamapp.WithSession(t.Context(), token)
	who, err := h.s.AddMember(otherSpace, api.AddMember{Kind: "person", Handle: "westreader", DisplayName: "西区查看", InitialPassword: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	role, err := h.s.CreateRole(otherSpace, api.RoleCreate{Name: "只读", Permissions: []string{"ai.use", "projects.read", "nodes.read", "engine.read", "logs.read", "services.read"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.Grant(otherSpace, grant(who, role, domain.Whole)); err != nil {
		t.Fatal(err)
	}
	first := mustLogin(t, h.s, "west", who.Handle, testSecret)
	if err = h.s.ChangePassword(first, api.PasswordChange{Current: testSecret, Next: testSecret + "-rotated"}); err != nil {
		t.Fatal(err)
	}
	otherSpace = mustLogin(t, h.s, "west", who.Handle, testSecret+"-rotated")
	if _, err = h.Status(otherSpace); err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if _, err = h.ContextPreview(otherSpace, api.AssistantSources{Sources: []api.AssistantSource{ref}}); !errors.Is(err, access.ErrDenied) {
			t.Fatal(ref.Kind, err)
		}
	}
	if _, err = h.Session(otherSpace, api.AssistantSessionRef{ID: out.SessionID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal(err)
	}
}
