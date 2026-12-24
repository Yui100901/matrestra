// Package probe performs direct, bounded checks. Resolve once, enforce the
// destination policy on each answer and dial that IP while preserving TLS SNI.
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/services/domain"
)

type HTTP struct {
	Allowed []netip.Prefix
	Roots   *x509.CertPool
	Lookup  func(context.Context, string, string) ([]netip.Addr, error)
}

func New(extra string) (HTTP, error) {
	h := HTTP{}
	if extra == "" {
		return h, nil
	}
	for part := range strings.SplitSeq(extra, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil || prefix.Bits() == 0 || prefix.Addr().Is4In6() {
			return HTTP{}, errors.New("invalid monitor network")
		}
		h.Allowed = append(h.Allowed, prefix.Masked())
	}
	return h, nil
}

var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32"),
}

func (h HTTP) permits(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.Zone() != "" || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	if ip.IsGlobalUnicast() && !ip.IsPrivate() {
		return true
	}
	for _, p := range h.Allowed {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

var denied = errors.New("destination denied")

func (h HTTP) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, denied
	}
	lookup := h.Lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	ips, err := lookup(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, denied
	}
	for _, ip := range ips {
		if !h.permits(ip) {
			return nil, denied
		}
	}
	var d net.Dialer
	for _, ip := range ips {
		var c net.Conn
		c, err = d.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return c, nil
		}
	}
	return nil, err
}

func (h HTTP) Collect(ctx context.Context, v api.ServiceAddress) (o api.ServiceObservation) {
	o.Stage, o.Quality, o.Certificate = "policy", "bad", "none"
	if !domain.ValidURL(v.Target, v.Source) {
		o.Cause = "blocked"
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(v.TimeoutMS)*time.Millisecond)
	defer cancel()
	tr := &http.Transport{DialContext: h.dial, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32768,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: h.Roots}}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", v.Target, nil)
	if err != nil {
		o.Cause = "blocked"
		return
	}
	req.Header.Set("User-Agent", "Matrestra-Monitor")
	start := time.Now()
	// RoundTrip never follows redirects. Never store a response body or header.
	resp, err := tr.RoundTrip(req)
	o.Value = time.Since(start).Milliseconds()
	if err != nil {
		var cert *tls.CertificateVerificationError
		var dns *net.DNSError
		switch {
		case ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded):
			o.Stage, o.Cause = "connect", "timeout"
		case errors.Is(err, denied):
			o.Stage, o.Cause = "policy", "blocked"
		case errors.As(err, &cert):
			o.Stage, o.Cause, o.Certificate = "tls", "certificate", "invalid"
			if len(cert.UnverifiedCertificates) > 0 {
				leaf := cert.UnverifiedCertificates[0]
				o.ExpiresAt = leaf.NotAfter.UnixMilli()
				if time.Now().After(leaf.NotAfter) {
					o.Cause, o.Certificate = "certificate_expired", "expired"
				}
			}
		case errors.As(err, &dns):
			o.Stage, o.Cause = "dns", "resolution"
		default:
			o.Stage, o.Cause = "connect", "unreachable"
		}
		return
	}
	resp.Body.Close()
	o.Stage, o.Quality, o.Status = "response", "good", resp.StatusCode
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		cert := resp.TLS.PeerCertificates[0]
		o.Certificate, o.ExpiresAt = "valid", cert.NotAfter.UnixMilli()
		if time.Until(cert.NotAfter) <= time.Duration(v.WarnDays)*24*time.Hour {
			o.Certificate = "expiring"
		}
	}
	switch {
	case o.Status != v.ExpectedStatus:
		o.Cause = "status"
	case o.Certificate == "expiring":
		o.Stage, o.Cause = "tls", "certificate_expiring"
	case v.LatencyMS > 0 && o.Value > int64(v.LatencyMS):
		o.Cause = "latency"
	}
	return
}
