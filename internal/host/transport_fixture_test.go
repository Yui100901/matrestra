//go:build iot || rooms || flows || mqtt || wss || sensors || resources || license || complete

package host

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/platform/config"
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
