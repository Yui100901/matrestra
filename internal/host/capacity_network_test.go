//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	broker "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
	"github.com/Yui100901/matrestra/sdk/terminal"
	mqttclient "github.com/Yui100901/matrestra/sdk/terminal/mqtt"
	stream "github.com/Yui100901/matrestra/sdk/terminal/wss"
)

// Each MQTT client has a separate credential and two topic prefixes, one
// for enrollment and one for its device. The bridge uses the existing ACL.
type sampleAccount struct {
	password, enrollment, device string
}
type sampleACL struct {
	broker.HookBase
	accounts map[string]sampleAccount
}

func (*sampleACL) ID() string { return "capacity-terminals" }
func (*sampleACL) Provides(v byte) bool {
	return v == broker.OnConnectAuthenticate || v == broker.OnACLCheck
}
func (a *sampleACL) OnConnectAuthenticate(c *broker.Client, p packets.Packet) bool {
	v, ok := a.accounts[string(p.Connect.Username)]
	return ok && c.Properties.ProtocolVersion == 5 && p.Connect.Clean && v.password == string(p.Connect.Password)
}
func (a *sampleACL) OnACLCheck(c *broker.Client, topic string, write bool) bool {
	v, ok := a.accounts[string(c.Properties.Username)]
	if !ok {
		return false
	}
	r, valid := mqtt5.Parse(topic)
	return valid && (r.Key == v.device || r.Key == v.enrollment) && r.Link == c.ID && (r.Request() == topic) == write
}

type sampleClient struct {
	*wireClient
	binding    device.Binding
	key        api.IssuedKey
	send       terminal.Transport
	connection io.Closer
	username   string
	lease      device.Lease
}

type sampleNetwork struct {
	lab                    *licenseLab
	clients                []*sampleClient
	broker                 brokerLab
	acl                    sampleACL
	origin                 string
	roots                  *x509.CertPool
	stopNative, stopBridge func()
}

var sampleProtocols = [...]string{"https", "wss", "mqtts"}

func prepareNetwork(t *testing.T, h *licenseLab, keys []api.IssuedKey) *sampleNetwork {
	n := &sampleNetwork{lab: h, acl: sampleACL{accounts: make(map[string]sampleAccount)}}
	for i, key := range keys {
		c := &sampleClient{key: key}
		c.wireClient = h.inviteClient(t, func(ctx context.Context, data []byte) (device.Response, error) {
			return c.send(ctx, data)
		}, fmt.Sprintf("synthetic-%d", i))
		if i%3 == 2 {
			id, err := device.KeyID(c.device.invite.Code)
			if err != nil {
				t.Fatal("MQTT enrollment")
			}
			c.username = rand.Text()
			n.acl.accounts[c.username] = sampleAccount{rand.Text(), id, "device." + c.device.invite.Device.ID}
		}
		n.clients = append(n.clients, c)
	}
	n.startBroker(t)
	n.startHost(t)
	t.Cleanup(n.closeClients)
	return n
}

func (n *sampleNetwork) startBroker(t *testing.T) {
	// The single-device principal in brokerLab is reserved and never issued
	// to the sample. Only the additional per-client accounts carry traffic.
	reserved := api.DeviceResult{Code: rand.Text() + "." + rand.Text(), Device: api.Device{ID: rand.Text()}}
	n.broker.listen(t, reserved)
	if err := n.broker.server.AddHook(&n.acl, nil); err != nil {
		t.Fatal("MQTT client ACL")
	}
}

func (n *sampleNetwork) startHost(t *testing.T) {
	run, err := brokerGateway(t.Context(), n.broker.cfg, n.lab.runtime(), n.lab.key)
	if err != nil {
		t.Fatal("MQTT bridge")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); run(ctx) }()
	n.stopBridge = func() {
		cancel()
		select {
		case <-done:
		case <-time.After(12 * time.Second):
			t.Fatal("bridge shutdown")
		}
	}
	t.Cleanup(n.stopBridge)
	n.broker.wait(t)
	_, n.origin, n.roots, n.stopNative = startChannel(t, n.lab.roleLab)
	for i := range n.clients {
		n.dial(t, i)
	}
}

func (n *sampleNetwork) dial(t *testing.T, i int) {
	c := n.clients[i]
	if c.connection != nil {
		_ = c.connection.Close()
		c.connection = nil
	}
	switch i % 3 {
	case 0:
		send, err := terminal.NewHTTPS(n.origin, n.roots)
		if err != nil {
			t.Fatal("HTTPS transport")
		}
		c.send = send
	case 1:
		conn, err := stream.Dial(t.Context(), "wss"+strings.TrimPrefix(n.origin, "https"), n.roots)
		if err != nil {
			t.Fatal("WSS transport")
		}
		c.send, c.connection = conn.Exchange, conn
	case 2:
		cfg := n.broker.node(false)
		cfg.Username, cfg.Password = c.username, []byte(n.acl.accounts[c.username].password)
		conn, err := mqttclient.Dial(t.Context(), cfg)
		if err != nil {
			t.Fatal("MQTT TLS transport")
		}
		c.send, c.connection = conn.Exchange, conn
	}
}

func (n *sampleNetwork) closeClients() {
	for _, c := range n.clients {
		if c.connection != nil {
			_ = c.connection.Close()
			c.connection = nil
		}
	}
}
