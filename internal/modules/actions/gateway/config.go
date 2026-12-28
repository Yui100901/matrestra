package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
)

// Address admits precisely the same HTTPS literal destinations as the startup
// allowlist. Neither transport accepts userinfo, DNS, proxies or redirects.
func Address(value string) (netip.AddrPort, bool) {
	a, err := netip.ParseAddrPort(value)
	return a, err == nil && a.Port() != 0 && a.Addr().Zone() == "" && !a.Addr().IsUnspecified() && !a.Addr().IsMulticast()
}

func Endpoint(e api.NodeEndpoint) (string, bool) {
	if e.Transport != "https" || e.ID == "" || e.Port < 1 || e.Port > 65535 {
		return "", false
	}
	a, ok := Address(net.JoinHostPort(e.Host, strconv.Itoa(e.Port)))
	return a.String(), ok
}

func expiry(data []byte) int64 {
	var until int64
	for len(bytes.TrimSpace(data)) != 0 {
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" {
			return 0
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return 0
		}
		if until == 0 || until > c.NotAfter.UnixMilli() {
			until = c.NotAfter.UnixMilli()
		}
		data = rest
	}
	return until
}

func Presets(g contract.Gateway) []api.ActionGateway {
	c, ok := g.(*client)
	if !ok || c == nil {
		return nil
	}
	var until int64
	if c.tls != nil && len(c.tls.Certificates) > 0 {
		if leaf, err := x509.ParseCertificate(c.tls.Certificates[0].Certificate[0]); err == nil {
			until = leaf.NotAfter.UnixMilli()
		}
	}
	var rows []api.ActionGateway
	for a := range c.allowed {
		rows = append(rows, api.ActionGateway{Address: a.String(), Protocol: "https", Source: "preset", Enabled: true, Preset: true, ClientUntil: until, CAUntil: c.caUntil})
	}
	return rows
}

type Credentials struct{ CA, Certificate, PrivateKey string }

func Configure(addr string, data Credentials, now time.Time) (contract.Gateway, api.GatewayTrust, string) {
	var info api.GatewayTrust
	a, ok := Address(addr)
	if !ok {
		return nil, info, "address"
	}
	pool := x509.NewCertPool()
	info.CAUntil = expiry([]byte(data.CA))
	if info.CAUntil == 0 || !pool.AppendCertsFromPEM([]byte(data.CA)) {
		return nil, info, "ca"
	}
	pair, err := tls.X509KeyPair([]byte(data.Certificate), []byte(data.PrivateKey))
	if err != nil {
		return nil, info, "key_pair"
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, info, "certificate"
	}
	info.ClientUntil = expiry([]byte(data.Certificate))
	fp := sha256.Sum256(leaf.Raw)
	info.Fingerprint = hex.EncodeToString(fp[:])
	if info.ClientUntil <= now.UnixMilli() || now.Before(leaf.NotBefore) {
		return nil, info, "expired"
	}
	valid := len(leaf.ExtKeyUsage) == 0
	for _, purpose := range leaf.ExtKeyUsage {
		if purpose == x509.ExtKeyUsageAny || purpose == x509.ExtKeyUsageClientAuth {
			valid = true
		}
	}
	if !valid {
		return nil, info, "certificate"
	}
	return &client{allowed: map[netip.AddrPort]bool{a: true}, caUntil: info.CAUntil, tls: &tls.Config{
		MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{pair}, NextProtos: []string{"http/1.1"},
	}}, info, ""
}

// With TLS 1.3, Dial can succeed before the server has accepted our client
// certificate. Require an HTTP response without ever posting a device action.
func Probe(ctx context.Context, g contract.Gateway, address string) (int64, string) {
	a, ok := Address(address)
	if !ok || g == nil {
		return 0, "address"
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	c, ok := g.(*client)
	if !ok || !c.allowed[a] {
		return 0, "address"
	}
	cfg := c.tls.Clone()
	cfg.ServerName = a.Addr().String()
	offered := false
	cfg.GetClientCertificate = func(req *tls.CertificateRequestInfo) (*tls.Certificate, error) {
		pair := &cfg.Certificates[0]
		if err := req.SupportsCertificate(pair); err != nil {
			return nil, err
		}
		offered = true
		return pair, nil
	}
	conn, err := (&tls.Dialer{Config: cfg}).DialContext(ctx, "tcp", address)
	if err != nil {
		return 0, "connect"
	}
	defer conn.Close()
	if !offered {
		return 0, "no_mtls"
	}
	end, _ := ctx.Deadline()
	if err = conn.SetDeadline(end); err != nil {
		return 0, "connect"
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if _, err = io.WriteString(conn, "OPTIONS * HTTP/1.1\r\nHost: "+address+"\r\nConnection: close\r\n\r\n"); err != nil {
		return 0, "connect"
	}
	response, err := http.ReadResponse(bufio.NewReader(io.LimitReader(conn, 16<<10)), &http.Request{Method: http.MethodOptions})
	if err != nil {
		return 0, "peer"
	}
	_ = conn.Close()
	_ = response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 && response.StatusCode != 404 && response.StatusCode != 405 && response.StatusCode != 501 {
		return 0, "peer"
	}
	return conn.(*tls.Conn).ConnectionState().PeerCertificates[0].NotAfter.UnixMilli(), ""
}
