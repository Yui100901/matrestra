package host

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"golang.org/x/crypto/ssh"
)

type incidentFixtureEngine struct {
	control.Engine
	reply func() (api.SSHIncidentDocker, error)
}

func (f incidentFixtureEngine) IncidentCatalog(context.Context) (api.SSHIncidentDocker, error) {
	return f.reply()
}

func TestSSHIncidentRuntimeAuthorizationAndHistory(t *testing.T) {
	var capture atomic.Bool
	var dockerScan atomic.Int32
	id := strings.Repeat("a", 64)
	addr, password, pin := systemHost(t, func(ch ssh.NewChannel) {
		if !capture.Load() {
			historyFixture("6.8")(ch)
			return
		}
		stream, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		defer stream.Close()
		req := <-reqs
		var cmd struct{ Command string }
		if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &cmd) != nil || !strings.Contains(cmd.Command, "echo matrestra-incident-v1") || req.Reply(true, nil) != nil {
			return
		}
		_, _ = io.WriteString(stream, "matrestra-incident-v1\n")
		var input json.RawMessage
		if json.NewDecoder(stream).Decode(&input) != nil {
			return
		}
		if string(input) == `{"containers":true}` {
			dockerScan.Add(1)
		} else if string(input) != "[]" {
			return
		}
		// An untrusted host cannot inject a Docker projection, even in
		// responses for members allowed to inspect process information.
		_, _ = fmt.Fprintf(stream, `{"intervalMs":720,"cpu":[{"pid":15,"name":"worker"}],"memory":[{"pid":17,"name":"http","unit":"http.service"}],"ports":[{"port":9000,"address":"127.0.0.1","protocol":"tcp","pid":15,"process":"worker"}],"notes":[],"owners":{"15":%q},"docker":{"items":[{"id":"forged"}]}}`, id)
		_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	})
	h := setupSSHFeatures(t, addr, "operator", password, []module.Bundle{projects.Bundle, engine.Bundle, delivery.Bundle, containers.Bundle}, "ssh.collect", "ssh.use")
	h.observe(t, pin)
	h.applySSH(t, api.SSHChange{Action: "trust", Identity: h.binding.Observed})
	h.probe(t, "connected")
	ref := h.binding.SSHRef
	capture.Store(true)
	sample := func() api.SSHIncident {
		t.Helper()
		v, err := h.svc.Incident(h.actor, ref)
		if err != nil || v.Status != "ready" || len(v.Memory) != 1 || v.Memory[0].Unit != "http.service" || len(v.Ports) != 1 || v.Ports[0].Port != 9000 {
			t.Fatal("host sample", v, err)
		}
		return v
	}
	if v := sample(); v.Docker != nil || dockerScan.Load() != 0 {
		t.Fatal("unexpected engine fallback", v)
	}
	s, err := control.New(h.runtime(), h.keyFor(t, control.KeyPurpose), nil, h.svc.Connect)
	if err != nil {
		t.Fatal(err)
	}
	s.Freeze = h.svc.Freeze
	h.svc.MountEngine = func() sshapp.MountEngine { return s }
	s.Discover = func(ctx context.Context, _ access.Subject, m contract.Target, guard control.Guard, do func(*ssh.Client) error) error {
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		return do(&ssh.Client{Conn: dockerProbeConn{engine: "engine-" + m.Binding.NodeID}})
	}
	calls := 0
	var revoke func()
	s.Connect = func(ctx context.Context, _ access.Subject, _ contract.Target, _ control.Policy, guard control.Guard, do func(control.Engine) error) error {
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		calls++
		return do(incidentFixtureEngine{reply: func() (api.SSHIncidentDocker, error) {
			if revoke != nil {
				revoke()
			}
			return api.SSHIncidentDocker{Status: "ready", Items: []api.SSHIncidentContainer{{ID: id, Name: "api-container", Ports: []api.SSHIncidentMapping{{Private: 80, Public: 8080, Protocol: "tcp", Address: "0.0.0.0"}}}}}, nil
		}})
	}
	role := h.create(t, "incident-docker", "containers.read", "containers.bind")
	grant := h.bind(t, h.user, role, domain.Whole)
	ticket, err := s.ServerDockerReview(h.actor, api.ServerDockerConfig{ServerID: ref.NodeID, Enabled: true, Socket: "/var/run/docker.sock"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ServerDockerApply(h.actor, ticket); err != nil {
		t.Fatal(err)
	}
	row := sample()
	if row.Docker == nil || row.Docker.Status != "ready" || len(row.Docker.Items) != 1 || calls != 1 || dockerScan.Load() != 1 {
		t.Fatal("missing authorized projection", row.Docker, calls, dockerScan.Load())
	}
	v := row.Docker.Items[0]
	if v.ID != id || len(v.PIDs) != 1 || v.PIDs[0] != 15 || len(v.Ports) != 1 || v.Ports[0].Public != 8080 {
		t.Fatal(v)
	}
	history := func(hidden bool) {
		t.Helper()
		data, err := h.svc.Metrics(h.actor, api.NodeRef{ID: ref.NodeID})
		if err != nil || !data.Inspections.CanInspect || len(data.Inspections.Incidents) < 2 {
			t.Fatal("lost SSH history", err)
		}
		raw, _ := json.Marshal(data.Inspections.Incidents)
		if strings.Contains(string(raw), "api-container") == hidden || strings.Contains(string(raw), "forged") || hidden && strings.Contains(string(raw), id) {
			t.Fatal("invalid historical authorization")
		}
	}
	history(false)
	revoke = func() {
		if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
			t.Fatal(err)
		}
	}
	if revoked := sample(); revoked.Docker != nil || calls != 2 {
		t.Fatal("stale response", revoked, calls)
	}
	history(true)
	if denied := sample(); denied.Docker != nil || calls != 2 || dockerScan.Load() != 2 {
		t.Fatal("unexpected engine access after revocation", calls, dockerScan.Load())
	}
	h.bind(t, h.user, role, domain.Whole)
	history(false)
	state, err := s.ServerDocker(h.actor, api.NodeRef{ID: ref.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	state.Config.Enabled = false
	off, err := s.ServerDockerReview(h.actor, state.Config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ServerDockerApply(h.actor, off); err != nil {
		t.Fatal(err)
	}
	history(true)
}
