package probe

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/domain"
)

func TestPinAllResolutionsAndDoNotRedirect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Redirect(w, r, "/secret", http.StatusFound)
	}))
	defer srv.Close()
	addr := api.ServiceAddress{Source: "http", Target: srv.URL, ExpectedStatus: 200, TimeoutMS: 1000}
	if o := (HTTP{}).Collect(t.Context(), addr); o.Cause != "blocked" || hits.Load() != 0 {
		t.Fatal(o)
	}
	h, err := New("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	if o := h.Collect(t.Context(), addr); o.Cause != "status" || o.Status != 302 || hits.Load() != 1 {
		t.Fatal(o, hits.Load())
	}
	h.Lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("169.254.169.254")}, nil
	}
	if o := h.Collect(t.Context(), addr); o.Cause != "blocked" || hits.Load() != 1 {
		t.Fatal(o)
	}
	for _, raw := range []string{"http://user@host", "http://host?q=anything", "http://host#frag", "http://host:65536", "file:///local", "http://[fe80::1%25eth0]"} {
		if domain.ValidURL(raw, "http") {
			t.Fatal("unsafe URL accepted")
		}
	}
}

func TestCertificateExpiryAndTimeout(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour), IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(204)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	srv.StartTLS()
	defer srv.Close()
	h, _ := New("127.0.0.1/32")
	addr := api.ServiceAddress{Source: "https", Target: srv.URL, ExpectedStatus: 204, TimeoutMS: 2000, WarnDays: 2}
	if o := h.Collect(t.Context(), addr); o.Cause != "certificate" {
		t.Fatal(o)
	}
	h.Roots = x509.NewCertPool()
	h.Roots.AddCert(srv.Certificate())
	if o := h.Collect(t.Context(), addr); o.Cause != "certificate_expiring" || o.Status != 204 || o.ExpiresAt == 0 {
		t.Fatal(o)
	}
	addr.WarnDays = 0
	if o := h.Collect(t.Context(), addr); o.Cause != "" || o.Certificate != "valid" {
		t.Fatal(o)
	}
	addr.Target += "/slow"
	addr.TimeoutMS = 150
	if o := h.Collect(t.Context(), addr); o.Cause != "timeout" {
		t.Fatal(o)
	}
}
