//go:build iot || rooms || sensors || complete

package host

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	iamapp "github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

func TestConsoleGateways(t *testing.T) {
	for _, key := range []string{"MATRESTRA_GATEWAYS", "MATRESTRA_GATEWAY_CA", "MATRESTRA_GATEWAY_CERT", "MATRESTRA_GATEWAY_KEY"} {
		t.Setenv(key, "")
	}
	server, _ := tlsFixture(t)
	client, pool := tlsFixtureFor(t, x509.ExtKeyUsageClientAuth)
	pair, err := tls.LoadX509KeyPair(server.DeviceCert, server.DeviceKey)
	if err != nil {
		t.Fatal(err)
	}
	commands := make(chan device.Command, 5)
	g := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cmd device.Command
		if r.Method != "POST" || r.URL.Path != "/device/v1/action" || len(r.TLS.VerifiedChains) == 0 || json.NewDecoder(r.Body).Decode(&cmd) != nil || !cmd.Valid() {
			t.Error("unexpected command")
			w.WriteHeader(400)
			return
		}
		commands <- cmd
		w.WriteHeader(202)
	}))
	g.TLS = &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool}
	g.StartTLS()
	defer g.Close()
	addr := g.Listener.Addr().(*net.TCPAddr)
	h := sensorFixture(t, actions.Bundle)
	_, owner, _ := h.operator(t, "network", "actions.gateways")
	_, sender, _ := h.operator(t, "sender", "actions.read", "actions.run", "actions.high")
	s := controls(t, h.roleLab)
	route := routeAction(t, h, addr.IP.String(), addr.Port)
	intent := dim(h.node)
	intent.EndpointID, intent.Action, intent.InputsJSON, intent.TimeoutSeconds = route, "reset", "{}", 300
	read := func(path string) string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	change := api.GatewayChange{Action: "save", Protocol: "https", Address: addr.String(), Name: "client", CA: read(server.DeviceCert), Certificate: read(client.DeviceCert), PrivateKey: read(client.DeviceKey)}
	if page, err := s.Gateways(owner); err != nil || len(page.Items) > 0 {
		t.Fatal(err)
	}
	if _, err = s.GatewayCheck(sender, change); !errors.Is(err, access.ErrDenied) {
		t.Fatal("operator configured gateway", err)
	}
	if result, err := s.GatewayCheck(owner, change); err != nil || result.Failure != "" || result.PeerUntil == 0 || len(commands) > 0 {
		t.Fatal("probe", result, err)
	}
	applied, err := s.GatewayApply(owner, change)
	if err != nil || applied.Failure != "" || applied.Gateway.TrustID == "" || applied.Gateway.Revision != 1 {
		t.Fatal("apply", applied, err)
	}
	ready := func(space string, want int) {
		t.Helper()
		if err := h.db.View(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			count, valid, err := s.GatewayReadiness(ctx, tx, space)
			if err != nil || count != want || valid != (want != 0) {
				t.Fatal("gateway readiness", space, count, valid, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	me, err := h.s.Me(owner)
	if err != nil {
		t.Fatal(err)
	}
	ready(me.Space.ID, 1)
	ready("other", 0)
	var sealed []byte
	if err = h.db.Read().QueryRowContext(t.Context(), "SELECT sealed FROM action_gateway_trusts WHERE id=?", applied.Gateway.TrustID).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("PRIVATE KEY")) {
		t.Fatal("unsealed key", err)
	}
	if _, err = s.GatewayApply(owner, change); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale overwrite", err)
	}
	invalid := change
	invalid.Revision = 1
	invalid.PrivateKey = read(server.DeviceKey)
	if result, err := s.GatewayApply(owner, invalid); err != nil || result.Failure != "key_pair" {
		t.Fatal("key mismatch", result, err)
	}
	invalid.PrivateKey = change.PrivateKey
	invalid.CA = change.Certificate
	if result, err := s.GatewayApply(owner, invalid); err != nil || result.Failure != "connect" {
		t.Fatal("untrusted peer", result, err)
	}
	s = controls(t, h.roleLab)
	page, err := s.Gateways(owner)
	if err != nil || len(page.Items) != 1 || len(page.Trusts) != 1 || page.Items[0] != applied.Gateway {
		t.Fatal("last good config", page, err)
	}
	if b, _ := json.Marshal(page); bytes.Contains(b, []byte("PRIVATE KEY")) {
		t.Fatal("private data in response")
	}
	op := submitAction(t, s, sender, intent)
	w := actionWorker(t, h, s)
	w.Cycle(t.Context())
	select {
	case cmd := <-commands:
		if cmd.OperationID != op.ID {
			t.Fatal("wrong operation")
		}
		if result, err := h.client.ReportResult(t.Context(), success(&cmd)); err != nil || result.State != "succeeded" {
			t.Fatal("receipt", err)
		}
	default:
		t.Fatal("no command")
	}
	pending := submitAction(t, s, sender, intent)
	revoke := api.GatewayChange{Action: "revoke", Address: addr.String(), Protocol: "https", Revision: 1}
	if result, err := s.GatewayApply(owner, revoke); err != nil || result.Gateway.Enabled {
		t.Fatal("revoke", err)
	}
	reuse := api.GatewayChange{Action: "save", Address: addr.String(), Protocol: "https", Revision: 2, TrustID: applied.Gateway.TrustID}
	if result, err := s.GatewayApply(owner, reuse); err != nil || result.Gateway.Revision != 3 {
		t.Fatal("reconnect", result, err)
	}
	w.Cycle(t.Context())
	if v, err := s.Get(sender, api.ActionRef{ID: pending.ID}); err != nil || v.State != "blocked" || len(commands) > 0 {
		t.Fatal("old command replayed", v.State, err)
	}
	if _, err = s.GatewayApply(owner, api.GatewayChange{Action: "forget", TrustID: reuse.TrustID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("referenced bundle was removable", err)
	}
	t.Setenv("MATRESTRA_GATEWAYS", addr.String())
	t.Setenv("MATRESTRA_GATEWAY_CA", server.DeviceCert)
	t.Setenv("MATRESTRA_GATEWAY_CERT", client.DeviceCert)
	t.Setenv("MATRESTRA_GATEWAY_KEY", client.DeviceKey)
	s = controls(t, h.roleLab)
	if page, err := s.Gateways(owner); err != nil || len(page.Items) != 1 || !page.Items[0].Preset || page.Items[0].Source != "console" {
		t.Fatal("override", err)
	}
	revoke.Revision = 3
	if _, err = s.GatewayApply(owner, revoke); err != nil {
		t.Fatal(err)
	}
	if nodes, err := s.Nodes(sender); err != nil || len(nodes) != 1 || len(nodes[0].Routes) != 0 {
		t.Fatal("revocation fell back to preset", err)
	}
	ready(me.Space.ID, 0)
	ready("other", 1)
	if out, err := s.GatewayApply(owner, api.GatewayChange{Action: "preset", Address: addr.String(), Protocol: "https", Revision: 4}); err != nil || out.Gateway.Source != "preset" || out.Gateway.Revision != 5 {
		t.Fatal("restore preset", out, err)
	}
	t.Setenv("MATRESTRA_GATEWAYS", "")
	t.Setenv("MATRESTRA_GATEWAY_CA", "")
	t.Setenv("MATRESTRA_GATEWAY_CERT", "")
	t.Setenv("MATRESTRA_GATEWAY_KEY", "")
	s = controls(t, h.roleLab)
	west, err := h.s.CreateSpace(h.admin, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := h.s.Switch(h.admin, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	other := iamapp.WithSession(t.Context(), token)
	who, err := h.s.AddMember(other, api.AddMember{Kind: "person", Handle: "westgateway", DisplayName: "西侧网关", InitialPassword: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	role, err := h.s.CreateRole(other, api.RoleCreate{Name: "网关", Permissions: []string{"actions.gateways"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.s.Grant(other, grant(who, role, domain.Whole)); err != nil {
		t.Fatal(err)
	}
	first := mustLogin(t, h.s, "west", who.Handle, testSecret)
	if err = h.s.ChangePassword(first, api.PasswordChange{Current: testSecret, Next: testSecret + "-rotated"}); err != nil {
		t.Fatal(err)
	}
	other = mustLogin(t, h.s, "west", who.Handle, testSecret+"-rotated")
	if otherPage, err := s.Gateways(other); err != nil || len(otherPage.Items) != 0 || len(otherPage.Trusts) != 0 {
		t.Fatal("cross-space list", err)
	}
	reuse.Revision = 0
	if _, err = s.GatewayApply(other, reuse); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cross-space reference", err)
	}
}
