//go:build delivery || containers || complete

package host

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type capturedDelivery struct {
	message []byte
	header  http.Header
	code    int
	reply   api.HookReply
}

// Only the internal bridge can reach this listener. The original payload and
// signature stay in memory and are replayed without re-signing.
func (p *pilotTeam) push(t *testing.T, j *pilotJob, version string) api.Artifact {
	t.Helper()
	r := router(func() bool { return true })
	deliveryhttp.Hooks(r, p.svc)
	path := "/hooks/gitea/" + j.hook.ID
	prior, err := p.graph.History(p.dev, j.parent)
	if err != nil {
		t.Fatal(err)
	}
	listen, err := net.Listen("tcp4", net.JoinHostPort(p4File(t, "bridge"), "0"))
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan capturedDelivery, 1)
	server := http.Server{ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != path || req.Method != http.MethodPost {
			http.NotFound(w, req)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
		if err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		v := httptest.NewRecorder()
		c := capturedDelivery{message: body, header: req.Header.Clone()}
		r.ServeHTTP(v, req)
		c.code = v.Code
		_ = json.Unmarshal(v.Body.Bytes(), &c.reply)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(v.Code)
		_, _ = w.Write(v.Body.Bytes())
		select {
		case result <- c:
		default:
		}
	})}
	defer server.Close()
	go func() {
		if err := server.Serve(listen); !errors.Is(err, http.ErrServerClosed) {
			t.Error("webhook server", err)
		}
	}()
	pilotDriver(t, "push", j.name, version, strconv.Itoa(listen.Addr().(*net.TCPAddr).Port)+path)
	var c capturedDelivery
	select {
	case c = <-result:
	case <-time.After(30 * time.Second):
		t.Fatal("no Gitea webhook")
	}
	id := c.header.Get("X-Gitea-Delivery")
	if c.code != 202 || c.reply.Decision != "accepted" || c.reply.Tracking == "" || id == "" {
		t.Fatal("push", c.code, c.reply.Decision)
	}
	replay := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(c.message))
	replay.Header = c.header
	w := httptest.NewRecorder()
	r.ServeHTTP(w, replay)
	var second api.HookReply
	if err := json.Unmarshal(w.Body.Bytes(), &second); err != nil || w.Code != 200 || second.Decision != "duplicate" || second.Tracking != c.reply.Tracking {
		t.Fatal("replay", err, w.Code, second.Decision)
	}
	for range 8 {
		p.worker.Cycle(t.Context())
	}
	h := &hookLab{deliveryLab: p.deliveryLab}
	logged := h.receipts(t, id)
	runs, err := p.graph.History(p.dev, j.parent)
	if err != nil || len(runs) != len(prior)+1 || len(logged) != 1 || logged[0].Result != "success" || logged[0].Tracking != c.reply.Tracking {
		t.Fatal("delivery", err, len(runs), len(prior), logged)
	}
	v := logged[0]
	commit := fixtureGit(t, filepath.Join(os.Getenv("MATRESTRA_P4_FIXTURE"), j.name), "rev-parse", "HEAD")
	if v.Commit != commit || v.LockID == "" || v.RunID == "" {
		t.Fatal("missing source receipt")
	}
	j.lastCommit = commit
	t.Log("webhook", j.name, version, id, c.reply.Tracking, v.LockID, v.RunID, v.Commit, "accepted 202 duplicate 200")
	a, _ := p.collect(t, j, v.RunID, version)
	if a.Repository != v.LockID {
		t.Fatal("unrelated artifact")
	}
	for _, pin := range a.Pins {
		if pin.Alias == j.alias && pin.Commit == commit {
			return a
		}
	}
	t.Fatal("unexpected revision")
	return api.Artifact{}
}

func (p *pilotTeam) exercise(t *testing.T, jobs []*pilotJob) {
	t.Helper()
	h := &hookLab{deliveryLab: p.deliveryLab}
	for _, j := range jobs {
		if j.alias == "catalog" {
			j.upstream = p.rules(p.qa).change(t, api.RuleChange{Action: "enable", RuleRef: j.upstream.RuleRef})
		}
		key := p.hooks[j.alias]
		rule := p.rules(p.dev).enable(t, api.RuleSpec{GraphID: j.parent.ID, Version: j.parent.Version, Entry: "entry", Source: "WEBHOOK", Issuer: "git." + p.set.ProjectID + "." + j.alias, MaxAgeSeconds: 300, Inputs: j.params})
		j.hook = h.bindHook(t, api.RepoTrigger{ProjectID: p.set.ProjectID, Alias: j.alias, Method: "hook", Input: "repository", CredentialID: key.ID, Version: key.Version, Rule: rule.RuleRef, Enabled: true})
		a := p.push(t, j, "A")
		if a.Digest != j.migration.Comparison.Digest {
			t.Fatal("non-reproducible build", j.name)
		}
		if j.alias == "catalog" {
			p.releaseSequence(t, j, a)
		}
	}
}

func (p *pilotTeam) releaseSequence(t *testing.T, j *pilotJob, a api.Artifact) {
	t.Helper()
	contents := func(first, second string) {
		t.Helper()
		if p.readCurrent(t, "prod1", p.service, "") != first+" catalog-ready canary true\n" || p.readCurrent(t, "prod2", p.service, "") != second+" catalog-ready canary true\n" {
			t.Fatal("production content", first, second)
		}
	}
	pilotDriver(t, "read", "current", "A")
	p.actor = p.publisher
	first := p.runRelease(t, p.reviewer, releaseInput(a.ID, "", p.one, p.two), "success")
	contents("A", "A")
	p.actor = p.dev
	b := p.push(t, j, "B")
	pilotDriver(t, "read", "current", "B")
	p.actor = p.publisher
	paused := p.runRelease(t, p.reviewer, releaseInput(b.ID, "", p.one, p.two), "paused")
	if paused.Targets[0].Reason != "health_failed" || paused.Targets[1].Phase != "skipped" {
		t.Fatal("unsafe batch")
	}
	contents("B", "A")
	restored := p.runRelease(t, p.reviewer, releaseInput(a.ID, first.ID, p.one), "success")
	target := restored.Targets[0]
	if target.Before.Slot != paused.Targets[0].ID || target.After.Digest != a.Digest || target.Artifact.BuildID != a.BuildID || target.Artifact.RunID != a.RunID || restored.ID == first.ID || restored.RestoreID != first.ID {
		t.Fatal("invalid rollback")
	}
	contents("A", "A")
	p.actor = p.dev
}

func (p *pilotTeam) stopHooks(t *testing.T, jobs []*pilotJob) {
	t.Helper()
	h := &hookLab{deliveryLab: p.deliveryLab}
	before, err := p.svc.Builds(p.dev, api.ProjectRef{ID: p.set.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range jobs {
		j.hook.Enabled = false
		h.bindHook(t, j.hook)
		p.rules(p.dev).change(t, api.RuleChange{Action: "disable", RuleRef: j.hook.Rule})
		if j.alias == "catalog" {
			p.rules(p.qa).change(t, api.RuleChange{Action: "disable", RuleRef: j.upstream.RuleRef})
			v := api.Artifact{ID: j.migration.Comparison.ArtifactID}
			if _, err := p.svc.PreviewDeploy(p.qa, deployInput(p.test, v)); !errors.Is(err, access.ErrDenied) {
				t.Fatal("freeze bypass", err)
			}
		}
		start := p.sampleRun(t, j)
		run, err := p.graph.Start(p.dev, start)
		if err == nil {
			for range 3 {
				p.worker.Cycle(t.Context())
			}
			status, err := p.graph.Progress(p.dev, api.RunRef{ID: run.ID})
			if err != nil || status.Run.Status == "success" || status.Run.Status == "running" {
				t.Fatal("build during withdrawal", err, status.Run.Status)
			}
		} else if !errors.Is(err, access.ErrDenied) {
			t.Fatal("unexpected freeze", err)
		}
	}
	after, err := p.svc.Builds(p.dev, api.ProjectRef{ID: p.set.ProjectID})
	if err != nil || len(before.Recent) != 5 || len(after.Recent) != len(before.Recent) {
		t.Fatal("unexpected build side effect", err, len(before.Recent), len(after.Recent))
	}
	t.Log("frozen", len(after.Recent), "builds before and after retry")
}
