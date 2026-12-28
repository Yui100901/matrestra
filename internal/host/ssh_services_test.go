package host

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
	"golang.org/x/crypto/ssh"
)

// Exercise the real SSH transport and tool handshake. No shell or systemctl
// process runs on the test machine.
func systemHost(t *testing.T, serve func(ssh.NewChannel)) (string, string, string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	password := rand.Text()
	cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if m.User() != "operator" || string(p) != password {
			return nil, errors.New("invalid test identity")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer c.Close()
				_ = c.SetDeadline(time.Now().Add(15 * time.Second))
				server, channels, global, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return // host-key observation stops before authentication
				}
				defer server.Close()
				wg.Go(func() { ssh.DiscardRequests(global) })
				for ch := range channels {
					serve(ch)
				}
			})
		}
	})
	t.Cleanup(func() { ln.Close(); wg.Wait() })
	return ln.Addr().String(), password, ssh.FingerprintSHA256(signer.PublicKey())
}

func TestSSHSystemServices(t *testing.T) {
	requests := make(chan string, 16)
	addr, password, pin := systemHost(t, func(ch ssh.NewChannel) { serveSystemUnits(ch, requests) })
	lab := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.use", "ssh.collect", "ssh.services")
	lab.observe(t, pin)
	lab.applySSH(t, api.SSHChange{Action: "trust", Identity: lab.binding.Observed})
	lab.probe(t, "connected")
	ref := api.NodeRef{ID: lab.binding.NodeID}
	list, err := lab.svc.ServiceList(lab.actor, ref)
	want := []api.SystemUnit{
		{Unit: "orders.service", Active: "active", Sub: "running", Description: "Orders API"},
		{Unit: "worker@1.service", Active: "failed", Sub: "failed", Description: "Orders worker"},
	}
	if err != nil || !list.CanControl || !slices.Equal(list.Items, want) {
		t.Fatalf("list = %+v, %v", list, err)
	}
	command := api.UnitCommand{NodeID: ref.ID, Action: "restart", Unit: "orders.service"}
	for _, unit := range []string{"orders.socket", "--all.service", "orders.service\nother.service"} {
		bad := command
		bad.Unit = unit
		if _, err := lab.svc.ServiceReview(lab.actor, bad); !errors.Is(err, access.ErrInvalid) {
			t.Fatalf("review invalid unit %q: %v", unit, err)
		}
	}
	apply := api.UnitApply{Command: command}
	if _, err := lab.svc.ServiceControl(lab.actor, apply); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing review", err)
	}
	ticket, err := lab.svc.ServiceReview(lab.actor, command)
	if err != nil || ticket.Token == "" {
		t.Fatal("review", err)
	}
	apply.Token = ticket.Token
	changed := apply
	changed.Command.Unit = "worker@1.service"
	if _, err := lab.svc.ServiceControl(lab.actor, changed); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused review for another service", err)
	}
	if len(requests) != 1 || <-requests != "list\n\n" {
		t.Fatal("unexpected SSH operation before confirmation")
	}
	if done, err := lab.svc.ServiceControl(lab.actor, apply); err != nil || !done.OK {
		t.Fatal("confirmed restart", err)
	}
	if _, err := lab.svc.ServiceControl(lab.actor, apply); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replayed review", err)
	}
	if len(requests) != 1 || <-requests != "restart\norders.service\n" {
		t.Fatal("expected exactly one restart on the reviewed unit")
	}
	pending, err := lab.svc.ServiceReview(lab.actor, command)
	if err != nil {
		t.Fatal("second review", err)
	}
	lab.svc.Protected = []hostpolicy.Host{{Fingerprint: pin, Stage: "production"}}
	if list, err := lab.svc.ServiceList(lab.actor, ref); err != nil || list.CanControl || !slices.Equal(list.Items, want) {
		t.Fatal("production service list should be read-only", list, err)
	}
	if _, err := lab.svc.ServiceReview(lab.actor, command); !errors.Is(err, access.ErrDenied) {
		t.Fatal("production control review", err)
	}
	apply.Token = pending.Token
	if _, err := lab.svc.ServiceControl(lab.actor, apply); !errors.Is(err, access.ErrDenied) {
		t.Fatal("production protection applied after review", err)
	}
	if len(requests) != 1 || <-requests != "list\n\n" {
		t.Fatal("unexpected production operation")
	}
}

func serveSystemUnits(ch ssh.NewChannel, requests chan<- string) {
	if ch.ChannelType() != "session" {
		_ = ch.Reject(ssh.Prohibited, "session only")
		return
	}
	stream, reqs, err := ch.Accept()
	if err != nil {
		return
	}
	defer stream.Close()
	req := <-reqs
	var exec struct{ Command string }
	if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &exec) != nil ||
		!strings.Contains(exec.Command, "echo matrestra-units-v1") || strings.Contains(exec.Command, "orders.service") {
		return
	}
	if req.Reply(true, nil) != nil {
		return
	}
	_, _ = io.WriteString(stream, "matrestra-units-v1\n")
	input, err := io.ReadAll(io.LimitReader(stream, 4097))
	if err != nil {
		return
	}
	requests <- string(input)
	switch string(input) {
	case "list\n\n":
		_, _ = io.WriteString(stream, "orders.service loaded active running Orders API\n"+
			"ignored.socket loaded active listening Socket\nworker@1.service loaded failed failed Orders worker\n")
	case "restart\norders.service\n":
	default:
		return
	}
	_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
}
