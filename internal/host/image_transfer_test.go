package host

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestImageTransferMirrorAndDistribute(t *testing.T) {
	f := distributionFixture(t)
	p := f.plan
	p.ToRegistry = true
	mirror := f.prepare(t, p, "preview")
	second := f.prepare(t, p, "preview")
	delivery := f.prepare(t, f.plan, "preview")
	if mirror.ID != second.ID || mirror.ID == delivery.ID || mirror.BatchID != delivery.BatchID ||
		mirror.Manifest != delivery.Manifest || !domain.Digest(mirror.Manifest) || f.src.layers.Load() != 0 {
		t.Fatal("batch digest, idempotency or layer-free preview")
	}
	// An actor cannot change an existing item with a replayed request ID.
	p.Replace = true
	if _, err := f.service.ImageTransferPreview(f.actor, p); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed request", err)
	}
	if got := f.run(t, mirror); got.State != "success" || got.Outcome != "verified" || f.dst.writes.Load() != 1 {
		t.Fatal("copy", got.State, got.Outcome)
	}
	if got := f.run(t, delivery); got.State != "success" || got.Outcome != "verified" || f.daemon.label != got.Image || f.daemon.imports != 1 || f.daemon.moves != 1 {
		t.Fatal("distribution", got.State, got.Outcome)
	}
	p.RequestID = "e69fe4b4-d77b-4462-b1fa-ffd716b67515"
	if got := f.run(t, f.prepare(t, p, "preview")); got.State != "success" || got.Outcome != "transfer_present" || f.dst.writes.Load() != 1 || f.src.layers.Load() != 2 {
		t.Fatal("repeat", got.State, got.Outcome)
	}
	q := api.ContainerQuery{ProjectID: f.source.ProjectID}
	history, err := f.service.ImageTransferHistory(f.actor, q)
	if err != nil || len(history.Items) != 3 || history.More {
		t.Fatal("history", err)
	}
	raw, _ := json.Marshal(history)
	for _, s := range []string{"secret-", p.RequestID, `"` + f.service.Policies[0].Registry.Credential + `"`, "TransferSource", "TransferPlan", `"credential"`, "private failure"} {
		if strings.Contains(string(raw), s) {
			t.Fatal("private binding exposed")
		}
	}
	if _, err = f.service.ImageTransferHistory(f.reviewer, q); err == nil {
		t.Fatal("read-only user can access history")
	}
	_, peer, _ := f.operator(t, "peer", "projects.read", "delivery.read", "delivery.artifacts", "containers.read", "containers.image")
	if others, err := f.service.ImageTransferHistory(peer, q); err != nil || len(others.Items) != 0 {
		t.Fatal("peer history", err)
	}
	q.ID = mirror.ID
	if page, err := f.service.List(peer, q); err != nil || len(page.Items) > 0 {
		t.Fatal("peer receipt via list", err)
	}
	if _, err = f.service.ImageTransferRetry(f.actor, history.Items[0].ContainerRef); err == nil {
		t.Fatal("successful repeat")
	}
}

func TestImageTransferRetryRechecksSourceAndTarget(t *testing.T) {
	f := distributionFixture(t)
	p := f.plan
	p.ToRegistry = true
	f.dst.offline.Store(true)
	blocked := f.prepare(t, p, "failed")
	if blocked.Outcome != "transfer_target_unavailable" || !domain.Digest(blocked.Manifest) {
		t.Fatal("preview failure", blocked.Outcome)
	}
	if _, err := f.service.ImageTransferRetry(f.reviewer, blocked.ContainerRef); err == nil {
		t.Fatal("other actor")
	}
	f.dst.offline.Store(false)
	retry, err := f.service.ImageTransferRetry(f.actor, blocked.ContainerRef)
	if err != nil || retry.State != "preview" || retry.BatchID != blocked.BatchID || retry.Transfer.Attempt != 2 || retry.Transfer.RetryOf != blocked.ID || retry.Manifest != blocked.Manifest {
		t.Fatal("retry", err, retry.State)
	}
	if dup, err := f.service.ImageTransferRetry(f.actor, blocked.ContainerRef); err != nil || dup.ID != retry.ID {
		t.Fatal("duplicate retry")
	}
	f.src.changed.Store(true)
	if drifted := f.prepare(t, f.plan, "failed"); drifted.Outcome != "transfer_source_changed" || drifted.Manifest != blocked.Manifest {
		t.Fatal("batch drift", drifted.Outcome)
	}
	failed := f.run(t, retry)
	if failed.State != "failed" || failed.Outcome != "transfer_source_changed" || f.dst.writes.Load() != 0 || f.src.layers.Load() != 0 {
		t.Fatal("execution drift", failed.State, failed.Outcome)
	}
	f.src.changed.Store(false)
	again, err := f.service.ImageTransferRetry(f.actor, failed.ContainerRef)
	if err != nil || again.Transfer.Attempt != 3 || again.State != "preview" {
		t.Fatal("retry after drift", err)
	}
	f.dst.written.Store(true)
	f.dst.changed.Store(true)
	if drift := f.run(t, again); drift.Outcome != "transfer_target_changed" || f.dst.writes.Load() != 0 {
		t.Fatal("destination drift", drift.Outcome)
	}
}

func TestImageTransferDenialsAndLostReceipt(t *testing.T) {
	f := distributionFixture(t)
	p := f.plan
	p.Target.ProjectID += "other"
	if _, err := f.service.ImageTransferPreview(f.actor, p); err == nil || f.src.requests.Load() != 0 {
		t.Fatal("cross-project request")
	}
	p = f.plan
	p.ToRegistry = true
	f.vault.revoked = "registry.target"
	if _, err := f.service.ImageTransferPreview(f.actor, p); err == nil || f.src.requests.Load() != 0 {
		t.Fatal("missing target credential grant")
	}
	f.vault.revoked = ""
	queued := f.apply(t, f.prepare(t, p, "preview"), f.actor, "execute")
	f.vault.revoked = "registry.source"
	f.worker.Cycle(t.Context())
	if got := f.get(t, queued.ID); got.State != "failed" || got.Outcome != "stale_or_denied" || f.dst.writes.Load() != 0 {
		t.Fatal("revoked queued item", got.State, got.Outcome)
	}
	f.vault.revoked = ""
	f.daemon.label = domain.Sum([]byte("old"))
	if got := f.prepare(t, f.plan, "failed"); got.Outcome != "transfer_occupied" {
		t.Fatal("occupied tag", got.Outcome)
	}
	p = f.plan
	p.RequestID = "19f513ad-f1a7-429a-9102-91012645bdb2"
	p.Replace = true
	f.daemon.lose = true
	got := f.run(t, f.prepare(t, p, "preview"))
	if got.State != "review" || got.Outcome != "lost_receipt" || f.daemon.moves != 1 || !slices.Contains(got.Actions, "abandon") {
		t.Fatal("uncertain receipt", got.State, got.Outcome, got.Actions)
	}
	if _, err := f.service.ImageTransferRetry(f.actor, got.ContainerRef); err == nil {
		t.Fatal("blind retry")
	}
	f.worker.Cycle(t.Context())
	if f.daemon.moves != 1 {
		t.Fatal("effect replayed")
	}
	abandoned := f.apply(t, got, f.actor, "abandon")
	plan, err := f.service.ImageTransferRetry(f.actor, abandoned.ContainerRef)
	if err != nil || plan.State != "preview" || plan.Transfer.Previous != got.Image {
		t.Fatal("reconcile", err)
	}
	if final := f.run(t, plan); final.Outcome != "transfer_present" || f.daemon.moves != 1 {
		t.Fatal("replayed tag", final.Outcome)
	}
}
