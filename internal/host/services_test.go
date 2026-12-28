package host

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
		v, err := s.Review(writer, api.ServiceReview{Policy: policy})
		if err != nil {
			t.Fatal(err)
		}
		policy, err = s.Apply(writer, api.ServiceApply{Policy: policy, Token: v.Token})
		if err != nil {
			t.Fatal(err)
		}
	}
	save()
	directory := func(want string, alerts int, observed bool) {
		t.Helper()
		page, err := s.List(reader)
		if err != nil || len(page.Items) != 1 {
			t.Fatal("directory", err)
		}
		item := page.Items[0]
		if item.ID != policy.ID || item.Health != want || item.Alerts != alerts || (item.LastAt > 0) != observed {
			t.Fatal(want, alerts, observed, item)
		}
	}
	directory("pending", 0, false)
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
	if _, err := s.Review(reader, api.ServiceReview{Policy: policy}); !errors.Is(err, access.ErrDenied) {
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
	directory("unhealthy", 0, true) // The first failure is below threshold.
	t.Run("project address batch", func(t *testing.T) {
		q := api.ServiceAddressFilter{Targets: []string{good.URL, "https://unmatched.example", bad.URL}}
		before := hits.Load()
		page, err := s.Matches(reader, q)
		if err != nil || len(page.Items) != 1 || len(page.Items[0].Locations) != 2 {
			t.Fatal("matches", page, err)
		}
		locations := page.Items[0].Locations
		if locations[0].MatchIndex == nil || *locations[0].MatchIndex != 2 || locations[0].Health != "unhealthy" ||
			locations[1].MatchIndex == nil || *locations[1].MatchIndex != 0 || locations[1].Health != "healthy" {
			t.Fatal("request order", locations)
		}
		raw, err := json.Marshal(page)
		if err != nil || strings.Contains(string(raw), good.URL) || strings.Contains(string(raw), bad.URL) || hits.Load() != before {
			t.Fatal("private URL or extra probe", err)
		}
		q.Targets = q.Targets[:1]
		if p, err := s.Matches(reader, q); err != nil || len(p.Items) != 1 || len(p.Items[0].Locations) != 1 || p.Items[0].Health != "healthy" {
			t.Fatal("unmatched locations", p, err)
		}
		if p, err := s.Matches(h.admin, q); !errors.Is(err, access.ErrDenied) || len(p.Items) > 0 {
			t.Fatal("unauthorized", p, err)
		}
		if p, err := s.Matches(reader, api.ServiceAddressFilter{Target: good.URL}); err != nil || len(p.Items) != 1 || len(p.Items[0].Locations) != 1 || p.Items[0].Locations[0].MatchIndex != nil {
			t.Fatal("single address", p, err)
		}
		for _, bad := range []api.ServiceAddressFilter{{}, {Target: good.URL, Targets: q.Targets}, {Targets: []string{"file:///tmp"}}, {Targets: []string{good.URL, good.URL}}, {Targets: make([]string, 129)}} {
			if _, err := s.Matches(reader, bad); !errors.Is(err, access.ErrInvalid) {
				t.Fatal("invalid matches", bad, err)
			}
		}
	})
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
	directory("healthy", 0, true)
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
	directory("healthy", 0, true)
	// A replacement address has no measurement even if the removed ones do.
	policy.Addresses = []api.ServiceAddress{{Source: "http", Label: "新站", Target: bad.URL, ExpectedStatus: 200, TimeoutMS: 2000}}
	save()
	directory("pending", 0, false)
	if d, err = s.Detail(reader, ref()); err != nil || len(d.Latest) != 0 || len(d.History) == 0 {
		t.Fatal(err, d.Latest)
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
	saved, err := s.Apply(actor, api.ServiceApply{Policy: p})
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
	if page, err := s.List(actor); err != nil || len(page.Items) != 1 || page.Items[0].Health != "unavailable" {
		t.Fatal(page, err)
	}
}

func TestServiceManualAndScheduleImpact(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	member, actor, grant := h.operator(t, "monitor", "services.read", "services.probe", "services.create", "services.manage")
	_, editor, _ := h.operator(t, "editor", "services.create", "services.read", "services.manage")
	other := mustLogin(t, h.s, "east", "monitor", operatorProof().Password)
	var contacts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		contacts.Add(1)
		w.WriteHeader(503)
	}))
	defer srv.Close()
	direct, err := probe.New("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	var notices []string
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct,
		Notify: func(_ context.Context, _ *sql.Tx, _, _ string, e api.ServiceEvent) error {
			notices = append(notices, e.Kind)
			return nil
		}}
	p := api.ServicePolicy{Name: "手动策略", Owner: "平台", IntervalSeconds: 60, Failures: 3,
		Addresses: []api.ServiceAddress{{Label: "探测点", Source: "http", Target: srv.URL, TimeoutMS: 1000, ExpectedStatus: 200}}}
	create := api.ServiceApply{Policy: p, RequestID: "efb1f428-8ce3-4224-b82e-c0c83cf2f659"}
	// The same form may be submitted again before the first response arrives.
	type result struct {
		p   api.ServicePolicy
		err error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			p, err := s.Apply(actor, create)
			results <- result{p, err}
		}()
	}
	ok, duplicate := <-results, <-results
	if ok.err != nil {
		ok, duplicate = duplicate, ok
	}
	if ok.err != nil || ok.p.Revision != 1 || !errors.Is(duplicate.err, access.ErrConflict) || duplicate.p.ID != "" {
		t.Fatal("duplicate creation", ok.err, duplicate.err)
	}
	p = ok.p
	var count int
	if err = h.db.Read().QueryRow("SELECT count(*) FROM service_records WHERE next_at=0 AND job=''").Scan(&count); err != nil || count != 1 {
		t.Fatal("manual policy", err, count)
	}
	denied := func(ctx context.Context, p api.ServicePolicy, token string, want error) {
		t.Helper()
		if out, err := s.Apply(ctx, api.ServiceApply{Policy: p, Token: token}); !errors.Is(err, want) || out.ID != "" {
			t.Fatal("unexpected write", err)
		}
	}
	ticket := func() string {
		t.Helper()
		r, err := s.Review(actor, api.ServiceReview{Policy: p})
		if err != nil || r.Token == "" {
			t.Fatal("review", err)
		}
		return r.Token
	}
	save := func(token string) {
		t.Helper()
		next, err := s.Apply(actor, api.ServiceApply{Policy: p, Token: token})
		if err != nil || next.Revision != p.Revision+1 {
			t.Fatal("save", err)
		}
		p = next
	}
	previous := p
	p.Name = "调整手动策略"
	save("")
	denied(actor, previous, "", access.ErrConflict)
	denied(actor, p, "other", access.ErrDenied)
	if contacts.Load() != 0 {
		t.Fatal("contacted host during save")
	}
	p.Enabled = true
	denied(actor, p, "", access.ErrDenied)
	if _, err = s.Review(editor, api.ServiceReview{Policy: p}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("editor scheduled probes", err)
	}
	ack := ticket()
	denied(other, p, ack, access.ErrDenied)
	changed := p
	changed.IntervalSeconds++
	denied(actor, changed, ack, access.ErrConflict)
	h.now = h.now.Add(2 * time.Minute)
	denied(actor, p, ack, access.ErrDenied)
	save(ticket())
	if contacts.Load() != 0 {
		t.Fatal("probe before first tick")
	}
	p.Enabled = false
	denied(actor, p, "", access.ErrDenied)
	save(ticket())
	w := work.NewWorker(h.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	h.now = h.now.Add(time.Minute)
	w.Cycle(t.Context())
	w.Cycle(t.Context())
	if contacts.Load() != 0 {
		t.Fatal("disabled policy still dispatched")
	}
	probeOnce := func() {
		t.Helper()
		if _, err = s.Probe(actor, api.ServiceRef{ID: p.ID, Revision: p.Revision}); err != nil {
			t.Fatal(err)
		}
	}
	probeOnce()
	p.Owner = "仅修改资料"
	impact, err := s.Preview(actor, p)
	if err != nil || impact.RequiresConfirmation {
		t.Fatal("name only", err)
	}
	save("")
	// Changing a manual threshold can open an existing incident and notify.
	p.Failures = 1
	impact, err = s.Preview(actor, p)
	if err != nil || !impact.RequiresConfirmation || len(impact.Incidents) != 1 || impact.Incidents[0].Next != "open" || !impact.Incidents[0].Notify {
		t.Fatal("would open incident", impact, err)
	}
	denied(actor, p, "", access.ErrDenied)
	ack = ticket()
	probeOnce()
	denied(actor, p, ack, access.ErrConflict)
	if len(notices) != 0 {
		t.Fatal("unexpected notification", notices)
	}
	save(ticket())
	if len(notices) != 1 || notices[0] != "open" {
		t.Fatal(notices)
	}
	p.Addresses = []api.ServiceAddress{{Label: "新探测点", Source: "http", Target: srv.URL + "/new", TimeoutMS: 1000, ExpectedStatus: 200}}
	impact, err = s.Preview(actor, p)
	if err != nil || !impact.RequiresConfirmation || len(impact.Incidents) != 1 || impact.Incidents[0].Next != "retired" || !impact.Incidents[0].Notify {
		t.Fatal("retirement", impact, err)
	}
	denied(actor, p, "", access.ErrDenied)
	save(ticket())
	if len(notices) != 2 || notices[1] != "retired" || contacts.Load() != 2 {
		t.Fatal(notices, contacts.Load())
	}
	p.Enabled = true
	ack = ticket()
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	denied(actor, p, ack, access.ErrDenied)
	for action, want := range map[string]int{"services.save": 7, "impact.consume": 4, "confirmation.consume": 0} {
		if err = h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action=? AND subject=? AND outcome='ok'", action, member.ID).Scan(&count); err != nil || count != want {
			t.Fatal(action, err, count)
		}
	}
}

func TestServiceSchedulePinsCollectorRevision(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	_, actor, _ := h.operator(t, "keeper", "services.create", "services.read", "services.manage", "services.probe")
	revision := int64(3)
	s := monitor.Service{Runtime: h.runtime(), Index: index.Index, Optional: map[string]monitor.Collector{
		"ssh": {Revision: func(context.Context, *sql.Tx, access.Subject, string) (int64, error) { return revision, nil }},
	}}
	p := api.ServicePolicy{Name: "已固定来源", Owner: "值班", IntervalSeconds: 60, Failures: 1, Addresses: []api.ServiceAddress{
		{Source: "ssh", Label: "主机", Target: "server", TimeoutMS: 1000},
	}}
	v, err := s.Apply(actor, api.ServiceApply{Policy: p})
	if err != nil || v.Addresses[0].SourceRevision != 3 {
		t.Fatal(v, err)
	}
	v.Enabled = true
	ack, err := s.Review(actor, api.ServiceReview{Policy: v})
	if err != nil {
		t.Fatal(err)
	}
	revision++
	if _, err = s.Apply(actor, api.ServiceApply{Policy: v, Token: ack.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("collector changed", err)
	}
	if _, err = s.Review(actor, api.ServiceReview{Policy: v}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale collector", err)
	}
	v.Addresses[0].SourceRevision = revision
	if _, err = s.Review(actor, api.ServiceReview{Policy: v}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("forged revision", err)
	}
}
