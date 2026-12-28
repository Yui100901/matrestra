//go:build iot || rooms || sensors || resources || license || complete

package host

import (
	"bytes"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestDeviceConsoleListenerRotation(t *testing.T) {
	h := deviceOn(t, featureFixture(t, catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle))
	ctx := t.Context()
	c := h.issue(t, false)
	if err := h.s.InstallRoot(ctx, testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, h.s, "east", "root", testSecret)
	_, ordinary, _ := h.operator(t, "listener", "identity.listener")
	checks := moduleChecks{}
	var s *devices.TLSController
	start := func(preset config.Config) func() {
		ids, err := deviceService(ctx, h.runtime(), h.key)
		if err != nil {
			t.Fatal(err)
		}
		m := &deviceMux{routes: map[string]http.Handler{}}
		if err := bindHTTPS(ctx, m, ids, nil); err != nil {
			t.Fatal(err)
		}
		s, err = manageDeviceTLS(ctx, preset, h.runtime(), h.key, m, brokerOptions{checks: checks})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Close() })
		return func() { _ = m.Close() }
	}
	stop := start(config.Config{})
	status := func() api.DeviceTLSStatus {
		v, err := s.Status(root)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if status().State != "disabled" || checks["https"]()[0].Ready {
		t.Fatal("unexpected device listener")
	}
	if _, err := s.Status(ordinary); !errors.Is(err, access.ErrDenied) {
		t.Fatal("nonroot", err)
	}
	reserve := func() net.Listener {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		return ln
	}
	read := func(path string) string {
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	first, firstPool := tlsFixture(t)
	second, secondPool := tlsFixture(t)
	held := reserve()
	change := api.DeviceTLSChange{Action: "replace", Listen: held.Addr().String(), ServerName: "127.0.0.1", Certificate: read(first.DeviceCert), PrivateKey: read(second.DeviceKey)}
	probe := func(in api.DeviceTLSChange, want string) api.DeviceTLSChange {
		t.Helper()
		in.Revision = status().Revision
		v, err := s.Test(root, in)
		if err != nil || v.Trial != want || (v.Token != "") != (want == "verified") {
			t.Fatal("trial", want, v.Trial, err)
		}
		raw, _ := json.Marshal(v)
		if bytes.Contains(raw, []byte("PRIVATE KEY")) || bytes.Contains(raw, []byte("BEGIN CERTIFICATE")) {
			t.Fatal("private material exposed")
		}
		return api.DeviceTLSChange{Token: v.Token, Revision: v.Revision}
	}
	commit := func(ticket api.DeviceTLSChange) api.DeviceTLSStatus {
		t.Helper()
		out, err := s.Apply(root, ticket)
		if err != nil || out.Trial != "verified" || out.Revision != ticket.Revision+1 {
			t.Fatal("switch", out.Trial, err)
		}
		if _, err := s.Apply(root, ticket); !errors.Is(err, access.ErrConflict) {
			t.Fatal("replay", err)
		}
		return out
	}
	probe(change, "key_mismatch")
	change.PrivateKey = read(first.DeviceKey)
	change.ServerName = "other.example"
	probe(change, "hostname")
	change.ServerName = "127.0.0.1"
	probe(change, "occupied")
	_ = held.Close()
	ticket := probe(change, "verified")
	if _, err := s.Apply(ordinary, ticket); !errors.Is(err, access.ErrDenied) {
		t.Fatal("delegated", err)
	}
	firstState := commit(ticket)
	if !checks["https"]()[0].Ready || firstState.Current.KeyRef == "" || firstState.Current.Fingerprint == "" || firstState.Current.NotAfter <= time.Now().UnixMilli() {
		t.Fatal("missing endpoint details")
	}
	connect := func(addr string, pool *x509.CertPool, enroll bool) {
		t.Helper()
		send, err := terminal.NewHTTPS("https://"+addr, pool)
		if err != nil {
			t.Fatal(err)
		}
		if enroll {
			res, err := send(ctx, c.sign(t, c.enrollment(h.space, h.node.TypeID, c.invite.Code)))
			if err != nil || res.Code != device.OK {
				t.Fatal("enroll", err, res.Code)
			}
		}
		client, err := terminal.New(terminal.Identity{ID: c.invite.Device.ID, KeyVersion: 1, Capability: h.node.Version}, c.key, send, func() time.Time { return h.now })
		if err != nil {
			t.Fatal(err)
		}
		if err = client.Connect(ctx); err != nil {
			t.Fatal("reconnect", err)
		}
		if err = client.Renew(ctx); err != nil {
			t.Fatal("renew", err)
		}
	}
	connect(change.Listen, firstPool, true)
	if status().Affected != 1 {
		t.Fatal("missing device impact")
	}
	change.Certificate, change.PrivateKey = read(second.DeviceCert), read(second.DeviceKey)
	rotated := commit(probe(change, "verified"))
	if rotated.Current.Fingerprint == firstState.Current.Fingerprint || rotated.Previous == nil || rotated.Previous.Fingerprint != firstState.Current.Fingerprint {
		t.Fatal("did not rotate on same socket")
	}
	connect(change.Listen, secondPool, false)
	next := reserve()
	addr := next.Addr().String()
	_ = next.Close()
	move := api.DeviceTLSChange{Action: "move", Listen: addr}
	token := probe(move, "verified")
	occupied, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := s.Apply(root, token)
	_ = occupied.Close()
	if err != nil || failed.Trial != "occupied" || failed.Current.Listen != change.Listen {
		t.Fatal("port raced", err)
	}
	connect(change.Listen, secondPool, false)
	moved := commit(probe(move, "verified"))
	if moved.Current.KeyRef != rotated.Current.KeyRef {
		t.Fatal("move replaced credential")
	}
	connect(addr, secondPool, false)
	var body []byte
	if err := h.db.Read().QueryRowContext(ctx, "SELECT current_value FROM device_tls_settings WHERE singleton=1").Scan(&body); err != nil || bytes.Contains(body, []byte("PRIVATE KEY")) || bytes.Contains(body, []byte("console")) {
		t.Fatal("unsealed", err)
	}
	stop()
	preset := reserve()
	first.DeviceListen = preset.Addr().String()
	_ = preset.Close()
	start(first)
	if status().Current.Listen != addr || !status().Preset {
		t.Fatal("missing override")
	}
	connect(addr, secondPool, false)
	commit(probe(api.DeviceTLSChange{Action: "rollback"}, "verified"))
	connect(change.Listen, secondPool, false)
	commit(probe(api.DeviceTLSChange{Action: "preset"}, "verified"))
	connect(first.DeviceListen, firstPool, false)
	commit(probe(api.DeviceTLSChange{Action: "disable"}, "verified"))
	if checks["https"]()[0].Ready || status().State != "disabled" {
		t.Fatal("still listening")
	}
}
