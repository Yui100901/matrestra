//go:build sensors || resources || license || complete

package host

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/https"
	channel "github.com/Yui100901/matrestra/internal/modules/https/http"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// The fixture clock is also read by independent net/http goroutines.
func (h *roleLab) wireClock() func(time.Duration) {
	var now atomic.Int64
	now.Store(h.now.UnixMilli())
	h.bus.Now = func() time.Time { return time.UnixMilli(now.Load()) }
	return func(delta time.Duration) {
		h.now = h.now.Add(delta)
		now.Store(h.now.UnixMilli())
	}
}

func tlsFixture(t *testing.T) (config.Config, *x509.CertPool) {
	return tlsFixtureFor(t, x509.ExtKeyUsageServerAuth)
}
func tlsFixtureFor(t *testing.T, use x509.ExtKeyUsage) (config.Config, *x509.CertPool) {
	t.Helper()
	_, k, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{use}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	key, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	cfg := config.Config{Data: t.TempDir(), WebDir: t.TempDir(), DeviceListen: "127.0.0.1:0", DeviceCert: filepath.Join(root, "cert"), DeviceKey: filepath.Join(root, "private")}
	raw := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(cfg.DeviceCert, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.DeviceKey, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		t.Fatal("certificate")
	}
	return cfg, pool
}

func startChannel(t *testing.T, h *roleLab) (terminal.Transport, string, *x509.CertPool, func()) {
	t.Helper()
	cfg, pool := tlsFixture(t)
	ln, handler, err := deviceGateway(t.Context(), cfg, h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	url := "https://" + ln.Addr().String()
	send, err := terminal.NewHTTPS(url, pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- serveListener(ctx, ln, handler, func() {}, true) }()
	stop := func() {
		if done == nil {
			return
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		done = nil
	}
	t.Cleanup(stop)
	return send, url, pool, stop
}

func TestHTTPSAdmissionAndReplay(t *testing.T) {
	h := deviceOn(t, featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle))
	ctx := t.Context()
	c := h.issue(t, false)
	send, url, pool, stop := startChannel(t, h.roleLab)
	raw := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: pool}}}
	defer raw.CloseIdleConnections()
	for _, tc := range []struct {
		path, header string
		status       int
	}{
		{"/api/v1/login", "", 404}, {"/console/devices", "", 404}, {device.HTTPSPath + "?extra=1", "", 404},
		{device.HTTPSPath, "Authorization", 415}, {device.HTTPSPath, "Cookie", 415}, {device.HTTPSPath, "Content-Encoding", 415}, {device.HTTPSPath, "Origin", 415},
	} {
		req, _ := http.NewRequestWithContext(ctx, "POST", url+tc.path, strings.NewReader("CANARY"))
		req.Header.Set("Content-Type", device.ContentType)
		if tc.header != "" {
			req.Header.Set(tc.header, "CANARY")
		}
		res, err := raw.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || !res.Close || bytes.Contains(b, []byte("CANARY")) || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("listener separation", tc, res.StatusCode, err)
		}
	}
	bad := c.enrollment(h.space, "other-type", c.invite.Code)
	packet := c.sign(t, bad)
	check := func(p []byte, want device.Code) device.Response {
		t.Helper()
		r, err := send(ctx, p)
		if err != nil || r.Code != want {
			t.Fatalf("wanted %s got %s (err %v)", want, r.Code, err)
		}
		return r
	}
	check(packet, device.Denied)
	check(packet, device.Replayed)
	h.activate(t, "https", false)
	q := c.enrollment(h.space, h.node.TypeID, c.invite.Code)
	good := c.sign(t, q)
	check(good, device.Unavailable)
	h.activate(t, "https", true)
	check(good, device.OK)
	check(good, device.Replayed)
	client, err := terminal.New(terminal.Identity{ID: c.invite.Device.ID, KeyVersion: 1, Capability: h.node.Version}, c.key, send, func() time.Time { return h.now })
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if err = client.Renew(ctx); err != nil || !h.currentDevice(t).Online {
		t.Fatal("ordinary connection", err)
	}
	if err = client.Invoke(ctx, "activate", struct{}{}, nil); err == nil {
		t.Fatal("unexpected commercial access")
	}
	if err = client.Disconnect(ctx); err != nil || h.currentDevice(t).Online {
		t.Fatal("disconnect", err)
	}
	stop()
	h.reopen()
	h.s = newAccounts(t, h.lab)
	send, _, _, _ = startChannel(t, h.roleLab)
	check(good, device.Replayed)
	check(packet, device.Replayed)
}

func TestHTTPSPrivateKeySeparation(t *testing.T) {
	cfg, _ := tlsFixture(t)
	reject := func(in config.Config) {
		if ln, err := channel.Listen(in); err == nil {
			ln.Close()
			t.Fatal("accepted invalid TLS setup")
		} else if strings.Contains(err.Error(), in.DeviceKey) {
			t.Fatal("leaked TLS setup")
		}
	}
	other, _ := tlsFixture(t)
	other.DeviceKey = cfg.DeviceKey
	reject(other)
	wrong := cfg
	wrong.Data = filepath.Dir(cfg.DeviceKey)
	reject(wrong)
	wrong = cfg
	wrong.WebDir = filepath.Dir(cfg.DeviceKey)
	reject(wrong)
	if runtime.GOOS != "windows" {
		if err := os.Chmod(cfg.DeviceKey, 0644); err != nil {
			t.Fatal(err)
		}
		reject(cfg)
	}
}

func TestHTTPSPairedShutdown(t *testing.T) {
	manage, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := tlsFixture(t)
	ln, err := channel.Listen(cfg)
	if err != nil {
		t.Fatal(err)
	}
	handler := http.NotFoundHandler()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- runListeners(ctx, manage, handler, ln, handler, func() {}) }()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("other listener was not drained")
	}
	if c, err := net.DialTimeout("tcp", manage.Addr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("management listener stayed open")
	}
}

func expectRejection(t *testing.T, err error, code device.Code) {
	t.Helper()
	if !errors.Is(err, terminal.Rejection{Code: code}) {
		t.Fatal("expected", code, "got", err)
	}
}
