package domain

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestServiceAddressAndProductValidation(t *testing.T) {
	sample := func() api.ProjectService {
		return api.ProjectService{Service: "app", Name: " Site ", Products: []string{"app", "assets"},
			Addresses: []api.ProjectServiceAddress{{Name: " Site ", URL: " https://Example.ORG:8443/index "}, {Name: "Internal", URL: "http://[::1]:88"}}}
	}
	v := sample()
	if !NormalizeService(&v) || v.ServiceType != "API" || v.Name != "Site" || v.Addresses[0].Name != "Site" || v.Addresses[0].URL != "https://example.org:8443/index" {
		t.Fatal(v)
	}
	for _, url := range []string{"", "javascript:alert(1)", "http://", "http://:81", "ftp://example.org", "https://a:b@example.org", "https://user@example.org", "https://host:65536/", "http://a:0", "http://dev\\other", "https://a\nb", "http://[::1]:88"} {
		v := sample()
		v.Addresses[0].URL = url
		if NormalizeService(&v) {
			t.Errorf("accepted %q", url)
		}
	}
	v = sample()
	v.Products = []string{"site", "site"}
	if NormalizeService(&v) {
		t.Error("duplicate products")
	}
	v = sample()
	v.ServiceType = "other"
	if NormalizeService(&v) {
		t.Error("unknown service type")
	}
	v = sample()
	v.Description = strings.Repeat("甲", 501)
	if NormalizeService(&v) {
		t.Error("description too long")
	}
}
