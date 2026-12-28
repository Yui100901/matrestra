package host

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestSpaceLifecycleProbeSchedule(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	space, actor := h.scheduledSpace(t)
	var calls atomic.Int32
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(200) }))
	defer remote.Close()
	direct, err := probe.New("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct}
	p := api.ServicePolicy{Name: "只在后续周期探测", Owner: "测试", Enabled: true, IntervalSeconds: 30, Failures: 2,
		WindowStart: h.now.Add(time.Minute).UnixMilli(), WindowEnd: h.now.Add(2 * time.Minute).UnixMilli(),
		Addresses: []api.ServiceAddress{{Source: "http", Label: "主站", Target: remote.URL, ExpectedStatus: 200, TimeoutMS: 2000}}}
	ticket, err := s.Review(actor, api.ServiceReview{Policy: p})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(actor, api.ServiceApply{Policy: p, Token: ticket.Token}); err != nil {
		t.Fatal(err)
	}
	worker := work.NewWorker(h.bus)
	s.Register(worker)
	worker.OnError = func(err error) { t.Fatal(err) }
	cycle := func() {
		for range 3 {
			worker.Cycle(t.Context())
		}
	}
	if stopped := h.moveSpace(t, space.ID, "pause"); stopped.Work.Plans != 1 || !stopped.CanArchive {
		t.Fatal(stopped)
	}
	h.now = h.now.Add(4 * time.Minute)
	cycle()
	if list, err := s.List(actor); err != nil || len(list.Items) != 1 || list.Items[0].LastAt != 0 {
		t.Fatal(list, err)
	}
	h.moveSpace(t, space.ID, "archive")
	h.moveSpace(t, space.ID, "resume")
	cycle()
	if calls.Load() != 0 {
		t.Fatalf("probe replayed on resume: %d", calls.Load())
	}
	h.now = h.now.Add(31 * time.Second)
	cycle()
	if calls.Load() != 1 {
		t.Fatalf("expected future probe: %d", calls.Load())
	}
}
