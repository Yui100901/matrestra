package host

import (
	"context"
	"crypto/x509"
	"database/sql"
	"errors"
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
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func TestServiceMonitoringLifecycle(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	_, writer, binding := h.operator(t, "watcher", "services.create", "services.read", "services.manage", "services.probe", "catalog.read")
	_, reader, _ := h.operator(t, "observer", "services.read")
	var code, hits atomic.Int32
	code.Store(503)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1); w.WriteHeader(int(code.Load())) }))
	defer bad.Close()
	good := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	defer good.Close()
	direct, err := probe.New("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	direct.Roots = x509.NewCertPool()
	direct.Roots.AddCert(good.Certificate())
	var delivered []api.ServiceEvent
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct, Notify: func(_ context.Context, _ *sql.Tx, _, _ string, e api.ServiceEvent) error {
		delivered = append(delivered, e)
		return nil
	}}
	policy := api.ServicePolicy{Name: "门户", Owner: "东区", IntervalSeconds: 30, Failures: 2, WindowStart: h.now.Add(-time.Minute).UnixMilli(), WindowEnd: h.now.Add(time.Minute).UnixMilli(), Enabled: true,
		Addresses: []api.ServiceAddress{
			{Source: "http", Label: "主站", Target: bad.URL, ExpectedStatus: 200, TimeoutMS: 2000},
			{Source: "https", Label: "备站", Target: good.URL, ExpectedStatus: 200, TimeoutMS: 2000, WarnDays: 7},
		}}
	save := func() {
		t.Helper()
		v, err := s.Review(writer, api.ServiceReview{Policy: policy, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		policy, err = s.Apply(writer, api.ServiceApply{Policy: policy, Token: v.Token})
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	registry := &search.Registry{Runtime: h.runtime()}
	registry.Register("services", s.FindServices, "service")
	match := lookup(t, registry, reader, api.ResourceQuery{Keyword: "服务 门户"}, 1).Items[0]
	if match.ID != policy.ID || match.Status != "enabled" {
		t.Fatal(match)
	}
	lookup(t, registry, reader, api.ResourceQuery{Keyword: bad.URL}, 0)
	ref := func() api.ServiceRef { return api.ServiceRef{ID: policy.ID, Revision: policy.Revision} }
	q := api.WeekQuery{Day: h.now.UTC().Format(time.DateOnly), Zone: "UTC"}
	week, err := s.Week(reader, q)
	if err != nil || len(week.Items) != 1 || len(week.Items[0].Targets) != 1 || week.Items[0].Targets[0] != policy.ID ||
		week.Items[0].Starts[0] != policy.WindowStart || week.Items[0].End != policy.WindowEnd || hits.Load() != 0 {
		t.Fatal("quiet window", week, err)
	}
	if other, err := s.Week(h.admin, q); !errors.Is(err, access.ErrDenied) || len(other.Items) != 0 {
		t.Fatal("window leaked", err)
	}
	if _, err := s.Probe(reader, ref()); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader probed", err)
	}
	if _, err := s.Review(reader, api.ServiceReview{Policy: policy, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader changed policy", err)
	}
	run := func() api.ServiceDetail {
		t.Helper()
		d, err := s.Probe(writer, ref())
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := run()
	if d.Latest[0].Cause != "status" || d.Latest[1].ExpiresAt == 0 || d.Latest[1].Cause != "" || d.Incidents[0].State != "pending" {
		t.Fatal(d.Latest, d.Incidents)
	}
	run()
	d = run()
	if len(d.Incidents) != 1 || d.Incidents[0].State != "muted" || len(delivered) != 0 || len(d.History) != 6 || len(d.Events) != 2 {
		t.Fatal(d.Incidents, d.Events, delivered)
	}
	incident := d.Incidents[0].ID
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	w.Cycle(t.Context())
	h.now = h.now.Add(70 * time.Second)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	if len(delivered) != 1 || delivered[0].Kind != "open" || hits.Load() != 4 {
		t.Fatal(delivered, hits.Load())
	}
	list, err := s.List(reader)
	if err != nil || len(list.Items) != 1 || list.Items[0].Alerts != 1 || len(list.Sources) != 2 {
		t.Fatal(list, err)
	}
	code.Store(200)
	d = run()
	if len(delivered) != 2 || len(d.Incidents) != 1 || d.Incidents[0].ID != incident || d.Incidents[0].State != "recovered" {
		t.Fatal(d.Incidents, delivered)
	}
	stale := ref()
	policy.Name = "新门户"
	save()
	if _, err := s.Probe(writer, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale probe", err)
	}
	d, err = s.Detail(reader, ref())
	if err != nil || d.CanManage || d.CanProbe {
		t.Fatal(err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Minute)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	if hits.Load() != 5 {
		t.Fatal("scheduled after revocation")
	}
}

func TestServiceCollectorShutdown(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	_, actor, _ := h.operator(t, "reader", "services.read", "services.probe", "services.create")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	direct, _ := probe.New("127.0.0.1/32")
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct, Optional: map[string]monitor.Collector{
		"device": {Revision: func(context.Context, *sql.Tx, access.Subject, string) (int64, error) { return 1, nil },
			Collect: func(context.Context, access.Subject, api.ServiceAddress, func(context.Context, *sql.Tx) error) api.ServiceObservation {
				return api.ServiceObservation{Quality: "good"}
			}},
	}}
	p := api.ServicePolicy{Name: "双源", Owner: "东区", IntervalSeconds: 60, Failures: 1, Addresses: []api.ServiceAddress{
		{Source: "http", Label: "站点", Target: srv.URL, ExpectedStatus: 204, TimeoutMS: 2000},
		{Source: "device", Label: "设备", Target: "sensor", TimeoutMS: 2000},
	}}
	v, err := s.Review(actor, api.ServiceReview{Policy: p, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.Apply(actor, api.ServiceApply{Policy: p, Token: v.Token})
	if err != nil {
		t.Fatal(err)
	}
	ref := api.ServiceRef{ID: saved.ID, Revision: saved.Revision}
	d, err := s.Probe(actor, ref)
	if err != nil || d.Latest[1].Quality != "good" {
		t.Fatal(err, d.Latest)
	}
	delete(s.Optional, "device")
	d, err = s.Probe(actor, ref)
	if err != nil || d.Latest[0].Status != 204 || d.Latest[0].Cause != "" || d.Latest[1].Quality != "unavailable" || len(d.Incidents) != 0 {
		t.Fatal(err, d.Latest, d.Incidents)
	}
}
