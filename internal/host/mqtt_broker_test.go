//go:build iot || rooms || mqtt || complete

package host

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	broker "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
	"github.com/Yui100901/matrestra/sdk/terminal"
	mqttclient "github.com/Yui100901/matrestra/sdk/terminal/mqtt"
)

// A real loopback-only MQTT 5 broker. Each principal is provisioned out of
// band. The node may only publish requests and read its own reply topics.
type testACL struct {
	broker.HookBase
	device, enroll, serverPass, nodePass string
	ready                                chan struct{}
	published                            chan struct{}
	beforeSecond                         <-chan struct{}
	rejected, commands                   atomic.Int32
}

func (a *testACL) ID() string { return "scoped" }
func (a *testACL) Provides(v byte) bool {
	return v == broker.OnConnectAuthenticate || v == broker.OnACLCheck || v == broker.OnSubscribed || v == broker.OnPublished
}
func (a *testACL) OnConnectAuthenticate(c *broker.Client, p packets.Packet) bool {
	if c.Properties.ProtocolVersion != 5 || !p.Connect.Clean {
		return false
	}
	switch string(p.Connect.Username) {
	case "server":
		return string(p.Connect.Password) == a.serverPass
	case "node":
		return string(p.Connect.Password) == a.nodePass
	}
	return false
}
func (a *testACL) OnACLCheck(c *broker.Client, topic string, write bool) bool {
	if c.Net.Inline {
		return true
	}
	server := string(c.Properties.Username) == "server"
	if server && !write && slices.Contains(mqtt5.Requests(), topic) {
		return true
	}
	r, ok := mqtt5.Parse(topic)
	if ok && server {
		return (r.Reply() == topic) == write
	}
	if ok && (r.Key == a.device || r.Key == a.enroll) && r.Link == c.ID && (r.Request() == topic) == write {
		return true
	}
	a.rejected.Add(1)
	return false
}
func (a *testACL) OnSubscribed(c *broker.Client, _ packets.Packet, codes []byte) {
	if string(c.Properties.Username) == "server" && len(codes) == 4 {
		for _, q := range codes {
			if q != 1 {
				return
			}
		}
		select {
		case a.ready <- struct{}{}:
		default:
		}
	}
}
func (a *testACL) OnPublished(c *broker.Client, p packets.Packet) {
	if string(c.Properties.Username) == "server" && strings.HasSuffix(p.TopicName, "/commands/reply") && p.FixedHeader.Qos == 1 && !p.FixedHeader.Retain {
		if a.beforeSecond != nil && a.commands.Load() == 1 {
			<-a.beforeSecond
		}
		a.commands.Add(1)
		select {
		case a.published <- struct{}{}:
		default:
		}
	}
}

func (a *testACL) waitCommands(t *testing.T, want int32) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		if got := a.commands.Load(); got >= want {
			if got != want {
				t.Fatalf("unexpected command count: got %d, want %d", got, want)
			}
			return
		}
		select {
		case <-a.published:
		case <-timeout:
			t.Fatalf("timed out waiting for broker command callbacks: got %d, want %d", a.commands.Load(), want)
		}
	}
}

type brokerLab struct {
	beforeSecond <-chan struct{}
	cfg          config.Config
	roots        *x509.CertPool
	server       *broker.Server
	ws           *httptest.Server
	acl          *testACL
	address      string
	first        *mqttclient.Conn
}

func (b *brokerLab) listen(t *testing.T, admission api.DeviceResult) {
	t.Helper()
	if b.address == "" {
		b.cfg, b.roots = tlsFixture(t)
		b.address = b.cfg.DeviceListen
		key, err := device.KeyID(admission.Code)
		if err != nil {
			t.Fatal(err)
		}
		b.acl = &testACL{device: "device." + admission.Device.ID, enroll: key, nodePass: rand.Text(), serverPass: rand.Text(), ready: make(chan struct{}, 1), published: make(chan struct{}, 1), beforeSecond: b.beforeSecond}
		b.cfg.MQTTCA = b.cfg.DeviceCert
		b.cfg.MQTTUser = "server"
		b.cfg.MQTTPasswordFile = filepath.Join(filepath.Dir(b.cfg.DeviceKey), "broker-pass")
		if err := os.WriteFile(b.cfg.MQTTPasswordFile, []byte(b.acl.serverPass+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pair, err := tls.LoadX509KeyPair(b.cfg.DeviceCert, b.cfg.DeviceKey)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{pair}}
	s := broker.New(&broker.Options{InlineClient: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := s.AddHook(b.acl, nil); err != nil {
		t.Fatal(err)
	}
	ln := listeners.NewTCP(listeners.Config{ID: "loopback", Address: b.address, TLSConfig: tlsCfg})
	if err := s.AddListener(ln); err != nil {
		t.Fatal(err)
	}
	if err := s.Serve(); err != nil {
		t.Fatal(err)
	}
	b.address, b.server = ln.Address(), s
	b.cfg.MQTTURL = "mqtts://" + b.address
	b.ws = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mqtt" {
			http.NotFound(w, r)
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"mqtt"}})
		if err != nil {
			return
		}
		defer c.CloseNow()
		_ = s.EstablishConnection("loopback", websocket.NetConn(r.Context(), c, websocket.MessageBinary))
	}))
	b.ws.TLS = tlsCfg.Clone()
	b.ws.StartTLS()
	t.Cleanup(b.stop)
}
func (b *brokerLab) stop() {
	if b.server != nil {
		// Mochi v2.7.9's default listener closer calls Clients.Len under
		// Clients.RLock. A concurrent session deletion can then block both.
		// Stop this fixture's listener first, using a single-lock snapshot.
		s := b.server
		s.Listeners.Close("loopback", func(id string) {
			for _, c := range s.Clients.GetAll() {
				if c.Net.Listener == id && !c.Closed() {
					_ = s.DisconnectClient(c, packets.ErrServerShuttingDown)
				}
			}
		})
		s.Close()
		b.server = nil
		b.ws.Close()
	}
}
func (b *brokerLab) wait(t *testing.T) {
	t.Helper()
	select {
	case <-b.acl.ready:
	case <-time.After(15 * time.Second):
		t.Fatal("bridge subscriptions missing")
	}
}
func (b *brokerLab) node(ws bool) mqtt5.Config {
	addr := b.cfg.MQTTURL
	if ws {
		addr = "wss" + strings.TrimPrefix(b.ws.URL, "https") + "/mqtt"
	}
	return mqtt5.Config{URL: addr, Username: "node", Password: []byte(b.acl.nodePass), Roots: b.roots}
}
func (b *brokerLab) dial(t *testing.T, ws bool) *mqttclient.Conn {
	t.Helper()
	c, err := mqttclient.Dial(t.Context(), b.node(ws))
	if err != nil {
		t.Fatal("terminal", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func (b *brokerLab) start(t *testing.T, h *roleLab, admission api.DeviceResult) (terminal.Transport, func()) {
	t.Helper()
	b.listen(t, admission)
	run, err := brokerGateway(t.Context(), b.cfg, h.runtime(), h.key)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(12 * time.Second):
			t.Fatal("broker shutdown")
		}
	}
	t.Cleanup(stop)
	b.wait(t)
	b.first = b.dial(t, false)
	return b.first.Exchange, stop
}
