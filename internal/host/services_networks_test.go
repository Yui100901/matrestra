package host

import (
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	index "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/modules/services/probe"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestServiceNetworkImpact(t *testing.T) {
	h := featureFixture(t, catalog.Bundle, services.Bundle)
	_, writer, _ := h.operator(t, "networker", "services.read", "services.create", "services.manage", "platform.modules")
	_, reader, _ := h.operator(t, "reader", "services.read")
	direct, err := probe.New("10.10.2.0/24")
	if err != nil {
		t.Fatal(err)
	}
	s := &monitor.Service{Runtime: h.runtime(), Index: index.Index, Direct: direct}
	p := api.ServicePolicy{Name: "private", Owner: "east", Failures: 1, IntervalSeconds: 30,
		Addresses: []api.ServiceAddress{
			{Label: "api", Source: "http", Target: "http://10.10.1.1/path", ExpectedStatus: 200, TimeoutMS: 1000},
			{Label: "site", Source: "https", Target: "https://web.example/health", ExpectedStatus: 200, TimeoutMS: 1000},
			{Label: "old", Source: "http", Target: "http://10.10.2.2/path", ExpectedStatus: 200, TimeoutMS: 1000},
		}}
	policy, err := s.Review(writer, api.ServiceReview{Policy: p})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(writer, api.ServiceApply{Token: policy.Token, Policy: p}); err != nil {
		t.Fatal(err)
	}
	req := api.ServiceNetworkChange{Networks: []string{"10.10.1.1", "10.10.2.2"}}
	if _, err = s.PreviewNetworks(reader, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unexpected rule access", err)
	}
	redacted, err := s.PreviewNetworks(h.admin, req)
	if err != nil || len(redacted.Locations) != 0 {
		t.Fatal("scope disclosure", redacted, err)
	}
	v, err := s.PreviewNetworks(writer, req)
	if err != nil || len(v.Locations) != 3 || v.Locations[0].Effect != "allow" || v.Locations[1].Effect != "resolve" || v.Locations[2].Effect != "preset" ||
		v.Locations[0].Host != "10.10.1.1" || !slices.Equal(v.Overlaps, []string{"10.10.2.2/32"}) {
		t.Fatal("bad impact", v, err)
	}
	req.Token = v.Token
	altered := req
	altered.Networks = []string{"10.0.0.0/8"}
	if _, err = s.ApplyNetworks(writer, altered); err == nil {
		t.Fatal("widened after review")
	}
	req.Networks = v.Networks
	out, err := s.ApplyNetworks(writer, req)
	if err != nil || out.Revision != 1 || out.Installed != 1 || !slices.Equal(out.Networks, []string{"10.10.1.1/32", "10.10.2.2/32"}) {
		t.Fatal(out, err)
	}
	if _, err = s.ApplyNetworks(writer, req); err == nil {
		t.Fatal("ticket reuse")
	}
	req = api.ServiceNetworkChange{Networks: []string{}, Revision: out.Revision}
	v, err = s.PreviewNetworks(writer, req)
	if err != nil || len(v.Locations) != 3 || v.Locations[0].Effect != "deny" || v.Locations[2].Effect != "preset" {
		t.Fatal(v, err)
	}
	req.Token = v.Token
	out, err = s.ApplyNetworks(writer, req)
	if err != nil || out.Revision != 2 || len(out.Networks) != 0 || out.Installed != 1 {
		t.Fatal(out, err)
	}
}
