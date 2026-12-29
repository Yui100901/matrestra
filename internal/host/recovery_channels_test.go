package host

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/notifications"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Both original timelines complete between backup and recovery. A queued
// record in an older copy is not proof that the recipient saw nothing.
func TestRecoverySnapshotChannels(t *testing.T) {
	ctx := t.Context()
	t.Run("mail", func(t *testing.T) {
		h := mailFixture(t, featureFixture(t, vault.Bundle, notifications.Bundle))
		h.verify(t, h.sender, "recipient@example.org")
		h.now = h.now.Add(time.Second)
		queued, err := h.sendTest(t)
		if err != nil {
			t.Fatal(err)
		}
		h.latest(t, h.sender, "queued")
		restore := recoverySnapshot(t, h.lab)
		h.tick(t)
		if len(h.sent) != 2 || h.sent[1].ID != queued.ID {
			t.Fatal("mail not delivered on the original timeline")
		}
		r := restore()
		resumeRecovered(t, r)
		attachRecovered(t, h.roleLab, r)
		h.service.Runtime = h.roleLab.runtime()
		h.sender = mustLogin(t, h.s, "east", "mailer", operatorProof().Password)
		item := h.latest(t, h.sender, "unknown")
		if item.ID != queued.ID || item.NextAt != 0 {
			t.Fatal("old mail still pending")
		}
		w := work.NewWorker(h.bus)
		h.service.Register(w)
		for range 3 {
			h.now = h.now.Add(time.Minute)
			w.Cycle(ctx)
		}
		if len(h.sent) != 2 {
			t.Fatal("restored message was sent again")
		}
	})
	t.Run("container", func(t *testing.T) {
		h := newContainerLab(t, "test")
		preview := h.capture(t)
		queued := h.apply(t, h.capture(t), h.actor, "execute")
		restore := recoverySnapshot(t, h.lab)
		h.worker.Cycle(ctx)
		if h.get(t, queued.ID).State != "success" || h.runtime.captures != 1 {
			t.Fatal("missing original capture")
		}
		r := restore()
		report, err := r.bus.Report(ctx)
		if err != nil || len(report.Pending) != 1 || report.Pending[0].Kind != "job" {
			t.Fatal("unexpected pending jobs", err)
		}
		if err := r.bus.Reconcile(ctx, report.Pending[0], true); err != nil {
			t.Fatal(err)
		}
		resumeRecovered(t, r)
		var state string
		var row []byte
		var oldPreviews, locks int
		db := r.db.Read()
		if err := db.QueryRow("SELECT state,snapshot FROM containers_operations WHERE space_id=? AND id=?", h.space, queued.ID).Scan(&state, &row); err != nil {
			t.Fatal(err)
		}
		var item api.ContainerOperation
		if err := json.Unmarshal(row, &item); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT count(*) FROM containers_operations WHERE space_id=? AND id=?", h.space, preview.ID).Scan(&oldPreviews); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT count(*) FROM containers_locks WHERE space_id=? AND operation=?", h.space, queued.ID).Scan(&locks); err != nil {
			t.Fatal(err)
		}
		if oldPreviews != 0 || locks != 1 || state != "review" || item.State != state || item.Outcome != "restored" || item.Revision != queued.Revision+1 {
			t.Fatal("restored capture was not held", oldPreviews, locks, state, item.State, item.Outcome, item.Revision)
		}
	})
}

// This probe needs no vault secret. Merely pausing credentials therefore
// cannot prevent a historical policy reaching its old destination.
func TestRecoverySnapshotProbe(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	_, actor, _ := h.operator(t, "watcher", "services.create", "services.read", "services.manage", "services.probe", "catalog.read")
	var hits atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); w.WriteHeader(200) }))
	defer remote.Close()
	direct, err := probe.New("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct}
	policy := api.ServicePolicy{Name: "恢复探测", Owner: "演练", Enabled: true, IntervalSeconds: 30, Failures: 2,
		Addresses: []api.ServiceAddress{{Source: "http", Label: "本地", Target: remote.URL, ExpectedStatus: 200, TimeoutMS: 2000}}}
	save := func() {
		t.Helper()
		ticket, err := s.Review(actor, api.ServiceReview{Policy: policy})
		if err != nil {
			t.Fatal(err)
		}
		policy, err = s.Apply(actor, api.ServiceApply{Policy: policy, Token: ticket.Token})
		if err != nil {
			t.Fatal(err)
		}
	}
	exercise := func() {
		t.Helper()
		w := work.NewWorker(h.bus)
		w.OnError = func(err error) { t.Error(err) }
		s.Register(w)
		w.Cycle(t.Context())
		h.now = h.now.Add(11 * time.Second)
		for range 4 {
			w.Cycle(t.Context())
		}
	}
	save()
	restore := recoverySnapshot(t, h.lab)
	exercise()
	if hits.Load() != 1 {
		t.Fatal("probe not issued on the source", hits.Load())
	}
	r := restore()
	resumeRecovered(t, r)
	attachRecovered(t, h, r)
	s.Runtime = h.runtime()
	actor = mustLogin(t, h.s, "east", "watcher", operatorProof().Password)
	h.now = h.now.Add(2 * time.Minute)
	exercise()
	if hits.Load() != 1 {
		t.Fatal("historical policy still made a probe", hits.Load())
	}
	detail, err := s.Detail(actor, api.ServiceRef{ID: policy.ID, Revision: policy.Revision + 1})
	if err != nil || detail.Policy.Enabled || detail.Policy.Revision != policy.Revision+1 || len(detail.Policy.Addresses) != 1 || detail.Policy.Addresses[0].Target != remote.URL {
		t.Fatal("recovery did not preserve a disabled policy", err)
	}
	policy = detail.Policy
	policy.Enabled = true
	save()
	exercise()
	if hits.Load() != 2 {
		t.Fatal("explicitly re-enabled probe did not run", hits.Load())
	}
}
