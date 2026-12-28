package host

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/Yui100901/matrestra/api"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
)

func TestGiteaReleaseTags(t *testing.T) {
	h := hooksFixture(t)
	head := fixtureGit(t, h.dir, "rev-parse", "HEAD")
	fixtureGit(t, h.dir, "tag", "-a", "v1.2.3", "-m", "annotated")
	fixtureGit(t, h.dir, "tag", "1.2.4")
	obj := fixtureGit(t, h.dir, "rev-parse", "refs/tags/v1.2.3")
	if head == obj {
		t.Fatal("fixture must include an annotated tag")
	}

	change := h.push
	change.BuildOnFirstObservation = true
	if _, err := h.svc.PreviewHook(h.actor, api.RepoHookCommand{Trigger: change}); err == nil {
		t.Fatal("first poll flag on a webhook")
	}
	change.BuildOnFirstObservation = false
	change.TagPattern = "v**"
	if _, err := h.svc.PreviewHook(h.actor, api.RepoHookCommand{Trigger: change}); err == nil {
		t.Fatal("malformed selector")
	}
	change.TagPattern = "SEMVER"
	h.push = h.bindHook(t, change)
	h.send(t, "branch", "refs/heads/main", head, h.secret, 200, "ignored")
	h.send(t, "nonrelease", "refs/tags/other", head, h.secret, 200, "ignored")
	h.send(t, "deleted", "refs/tags/1.2.4", "0000000000000000000000000000000000000000", h.secret, 200, "ignored")
	first := h.send(t, "release-1", "refs/tags/v1.2.3", obj, h.secret, 202, "accepted")
	if v := h.receipts(t, first.Tracking); len(v) != 1 || v[0].Commit != head || v[0].Tag != "v1.2.3" {
		t.Fatal("raw annotated object escaped pinning", v)
	}
	body := []byte(fmt.Sprintf(`{"repository":{"id":97,"full_name":"demo/app"},"ref":"v1.2.3","ref_type":"tag","sha":"%s"}`, head))
	mac := hmac.New(sha256.New, []byte(h.secret))
	mac.Write(body)
	receipt := h.svc.Receive(t.Context(), ship.Push{ID: h.push.ID, Delivery: "release-alias", Event: "create", Body: body, Signature: hex.EncodeToString(mac.Sum(nil))})
	if receipt.Decision != "duplicate" || receipt.Tracking != first.Tracking {
		t.Fatal("overlapping create and push", receipt)
	}
	h.send(t, "release-2", "refs/tags/1.2.4", head, h.secret, 202, "accepted")
	other := commitSource(t, h.dir, "different")
	h.send(t, "moved", "refs/tags/1.2.4", other, h.secret, 503, "checkout")
	h.send(t, "missing", "refs/tags/4.1.0", other, h.secret, 503, "checkout")
	for range 6 {
		h.worker.Cycle(t.Context())
	}
	if h.effect.calls.Load() != 2 {
		t.Fatalf("expected two distinct releases, got %d", h.effect.calls.Load())
	}
	page, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: h.set.ProjectID})
	if err != nil || len(page.Locks) != 2 || page.Set.Items[0].Kind != "branch" || page.Set.Items[0].Ref != "main" {
		t.Fatal("manual branch or lock count changed", err)
	}
	tags := map[string]bool{}
	for _, lock := range page.Locks {
		p := lock.Pins[0]
		if p.Commit != head || p.Kind != "tag" {
			t.Fatal("missing concrete tag pin", p)
		}
		tags[p.Ref] = true
	}
	if !tags["v1.2.3"] || !tags["1.2.4"] {
		t.Fatal(tags)
	}
}

func TestGiteaBuildOnFirstPoll(t *testing.T) {
	h := hooksFixture(t)
	p := api.RepoTrigger{ProjectID: h.set.ProjectID, Alias: "app", Method: "poll", Rule: h.push.Rule, Seconds: 30, Enabled: true, TagPattern: "*"}
	if _, err := h.svc.PreviewHook(h.actor, api.RepoHookCommand{Trigger: p}); err == nil {
		t.Fatal("tag selector on a branch poller")
	}
	p.TagPattern = ""
	p.BuildOnFirstObservation = true
	p = h.bindHook(t, p)
	for _, want := range []string{"accepted", "unchanged"} {
		ticket, err := h.svc.HookReview(h.actor, api.RepoHookReview{Trigger: p, Action: "poll"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := h.svc.Poll(h.actor, api.RepoHookRef{ID: p.ID, Revision: p.Revision, Token: ticket.Token})
		if err != nil || got.Decision != want {
			t.Fatal(want, got, err)
		}
	}
	for range 4 {
		h.worker.Cycle(t.Context())
	}
	if h.effect.calls.Load() != 1 {
		t.Fatal("first observation was skipped or replayed")
	}
}
