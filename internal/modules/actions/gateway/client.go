// Package gateway is the optional outbound HTTPS adapter for pre-registered
// gateways. It accepts only literal IP:port pairs in a deployment allowlist.
package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	actions "github.com/Yui100901/matrestra/internal/modules/actions/contract"
	"github.com/Yui100901/matrestra/protocol/device"
)

var errConfig = errors.New("invalid device gateway configuration")

type client struct {
	allowed map[netip.AddrPort]bool
	tls     *tls.Config
	caUntil int64
}

func New(addresses, ca, cert, key string) (actions.Gateway, error) {
	if addresses == "" && ca == "" && cert == "" && key == "" {
		return nil, nil
	}
	allowed := map[netip.AddrPort]bool{}
	for _, item := range strings.Split(addresses, ",") {
		addr, err := netip.ParseAddrPort(strings.TrimSpace(item))
		if err != nil || addr.Port() == 0 || addr.Addr().Zone() != "" || addr.Addr().IsUnspecified() || addr.Addr().IsMulticast() {
			return nil, errConfig
		}
		allowed[addr] = true
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, errConfig
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errConfig
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return nil, errConfig
	}
	return &client{allowed: allowed, caUntil: expiry(pem), tls: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool, Certificates: []tls.Certificate{pair}, NextProtos: []string{"http/1.1"}}}, nil
}

// Readiness summarizes the admitted endpoints and client certificate only.
// It neither dials a device nor claims that a remote peer trusts this CA.
func Readiness(g actions.Gateway, now time.Time) (int, bool) {
	c, ok := g.(*client)
	if !ok || c == nil {
		return 0, false
	}
	n := len(c.allowed)
	if c.tls == nil || c.tls.RootCAs == nil || len(c.tls.Certificates) != 1 {
		return n, false
	}
	pair := c.tls.Certificates[0]
	if len(pair.Certificate) == 0 || pair.PrivateKey == nil {
		return n, false
	}
	leaf := pair.Leaf
	if leaf == nil {
		var err error
		leaf, err = x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return n, false
		}
	}
	return n, n > 0 && !now.Before(leaf.NotBefore) && now.Before(leaf.NotAfter)
}

func (c *client) Allowed(e api.NodeEndpoint) bool {
	if e.Transport != "https" || e.ID == "" || e.Port < 1 || e.Port > 65535 {
		return false
	}
	ip, err := netip.ParseAddr(e.Host)
	return err == nil && c.allowed[netip.AddrPortFrom(ip, uint16(e.Port))]
}

func (c *client) Open(ctx context.Context, e api.NodeEndpoint) (actions.Connection, error) {
	if !c.Allowed(e) {
		return nil, errConfig
	}
	addr := net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
	cfg := c.tls.Clone()
	cfg.ServerName = e.Host
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second}, Config: cfg}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	return &connection{Conn: conn, addr: addr}, nil
}

type connection struct {
	net.Conn
	addr string
}

// Send writes one request to the connection already checked before issue.
// No redirect, proxy lookup, automatic retry or response-body command.
func (c *connection) Send(ctx context.Context, v device.Command) bool {
	data, err := json.Marshal(v)
	if err != nil || len(data) > device.DataLimit {
		return false
	}
	until := time.UnixMilli(v.Deadline)
	if end := time.Now().Add(5 * time.Second); end.Before(until) {
		until = end
	}
	if ctx.Err() != nil || time.Now().After(until) || c.SetDeadline(until) != nil {
		return false
	}
	cancel := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+c.addr+"/device/v1/action", bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Close = true
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	if err := req.Write(c); err != nil {
		return false
	}
	response, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, 16<<10)), req)
	if err != nil {
		return false
	}
	_ = c.Close()
	_ = response.Body.Close()
	return response.StatusCode >= 200 && response.StatusCode < 300
}
