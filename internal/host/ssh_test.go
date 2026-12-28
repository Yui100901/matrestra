package host

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	inventory "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

type sshLab struct {
	*roleLab
	actor      context.Context
	user       api.Member
	svc        *sshapp.Service
	secrets    *vaultapp.Service
	config     api.SSHConfig
	binding    api.SSHBinding
	credential api.Credential
}

func setupSSH(t *testing.T, addr, user, password string) *sshLab {
	t.Helper()
	return setupSSHFeatures(t, addr, user, password, nil)
}

func setupSSHFeatures(t *testing.T, addr, user, password string, extra []module.Bundle, points ...string) *sshLab {
	t.Helper()
	h := featureFixture(t, append([]module.Bundle{catalog.Bundle, nodes.Bundle, vault.Bundle, remote.Bundle}, extra...)...)
	member, actor, _ := h.operator(t, "operator", append([]string{"nodes.types", "nodes.define", "nodes.create", "nodes.read", "nodes.manage", "ssh.read", "ssh.probe", "ssh.manage", "ssh.observe", "ssh.trust", "vault.manage", "vault.use"}, points...)...)
	return registerSSH(t, h, member, actor, addr, user, password, "构建机")
}
func registerSSH(t *testing.T, h *roleLab, member api.Member, actor context.Context, addr, user, password, alias string) *sshLab {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	number, err := strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	s := nodeService(h)
	def := sampleType("计算节点" + alias)
	def.Kind = "server"
	ty, err := s.Publish(actor, api.PublishNodeType{Definition: def})
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.Save(actor, api.SaveNode{Change: api.NodeChange{Action: "create", Name: alias, TypeID: ty.ID, Version: ty.Version, Endpoints: []api.NodeEndpoint{{Label: "SSH", Transport: "ssh", Host: host, Port: number, Capabilities: []string{}}}}})
	if err != nil {
		t.Fatal(err)
	}
	node, err := s.Detail(actor, api.NodeRef{ID: n.ID})
	if err != nil {
		t.Fatal(err)
	}
	v, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	r := &sshLab{roleLab: h, actor: actor, user: member, svc: &sshapp.Service{Runtime: h.runtime(), Resolve: inventory.Resolve, Inventory: inventory.Inventory, Vault: v}, secrets: v}
	r.config = api.SSHConfig{EndpointID: node.Endpoints[0].ID, Method: "password", User: user}
	r.binding.SSHRef = api.SSHRef{NodeID: n.ID, NodeRevision: n.Revision}
	r.changeSecret(t, api.VaultChange{Action: "create", Name: "受控连接" + alias, Purpose: "connection"}, password)
	r.attach(t)
	return r
}

func (r *sshLab) changeSecret(t *testing.T, c api.VaultChange, value string) {
	t.Helper()
	c.ID, c.Revision = r.credential.ID, r.credential.Revision
	v, err := r.secrets.Review(r.actor, api.VaultReview{Change: c, Value: value, Proof: operatorProof()})
	if err != nil {
		t.Fatal(c.Action, err)
	}
	r.credential, err = r.secrets.Apply(r.actor, api.VaultApply{Change: c, Value: value, Token: v.Token})
	if err != nil {
		t.Fatal(c.Action, err)
	}
}

func (r *sshLab) attach(t *testing.T) {
	t.Helper()
	r.changeSecret(t, api.VaultChange{Action: "attach", Kind: "connection", Target: r.config.EndpointID, MemberID: r.user.ID}, "")
	r.config.CredentialID, r.config.Version = r.credential.ID, r.credential.Version
	r.applySSH(t, api.SSHChange{Action: "configure", Config: r.config})
}

func (r *sshLab) applySSH(t *testing.T, c api.SSHChange) {
	t.Helper()
	c.SSHRef = r.binding.SSHRef
	in := api.SSHReview{Change: c}
	// Keep exercising the old client's first-setup ticket as well.
	if c.Revision == 0 || c.Action == "trust" && r.binding.State == "changed" {
		in.Proof = operatorProof()
	}
	review, err := r.svc.Review(r.actor, in)
	if err != nil {
		t.Fatal(c.Action, err)
	}
	r.binding, err = r.svc.Apply(r.actor, api.SSHApply{Change: c, Token: review.Token})
	if err != nil {
		t.Fatal(c.Action, err)
	}
}

func (r *sshLab) observe(t *testing.T, pin string) {
	t.Helper()
	obs, err := r.svc.Observe(r.actor, r.binding.SSHRef)
	if err != nil || obs.Status != "pending" || obs.Binding.Observed.Fingerprint != pin {
		t.Fatal("missing observation", err)
	}
	r.binding = obs.Binding
}

func (r *sshLab) probe(t *testing.T, status string) {
	t.Helper()
	out, err := r.svc.Probe(r.actor, r.binding.SSHRef)
	if err != nil || out.Status != status {
		t.Fatal("probe", out.Status, err)
	}
	r.binding = out.Binding
}

func TestHostSSHAdmissionAndRotation(t *testing.T) {
	var active atomic.Pointer[ssh.ServerConfig]
	var channels, attempts atomic.Int32
	rotate := func(password string) string {
		t.Helper()
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		key, err := ssh.NewSignerFromKey(private)
		if err != nil {
			t.Fatal(err)
		}
		cfg := &ssh.ServerConfig{PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			attempts.Add(1)
			if m.User() == "operator" && string(p) == password {
				return nil, nil
			}
			return nil, errors.New("denied")
		}}
		cfg.AddHostKey(key)
		active.Store(cfg)
		return ssh.FingerprintSHA256(key.PublicKey())
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			wg.Go(func() {
				defer c.Close()
				server, ch, req, err := ssh.NewServerConn(c, active.Load())
				if err != nil {
					return
				}
				defer server.Close()
				wg.Go(func() {
					for x := range ch {
						channels.Add(1)
						x.Reject(ssh.Prohibited, "denied")
					}
				})
				for r := range req {
					r.Reply(false, nil)
				}
			})
		}
	})
	defer func() { l.Close(); wg.Wait() }()
	password := rand.Text()
	first := rotate(password)
	r := setupSSHFeatures(t, l.Addr().String(), "operator", password, nil, "ssh.collect")
	_, reader, _ := r.operator(t, "reader", "nodes.read", "ssh.read", "ssh.probe", "vault.use")
	checkProbe := func(status string) {
		t.Helper()
		item, err := r.svc.Detail(reader, api.NodeRef{ID: r.binding.NodeID})
		if err != nil || item.ProbeStatus != status || (item.ProbedAt > 0) != (status != "") {
			t.Fatal("last explicit probe", item.ProbeStatus, item.ProbedAt, err)
		}
		if status == "" && len(item.Probes) != 0 || status != "" && (len(item.Probes) != 1 ||
			item.Probes[0].At != item.ProbedAt || item.Probes[0].Status != status) {
			t.Fatal("probe log crossed binding revisions", item.Probes)
		}
		rows, err := r.svc.Statuses(reader)
		if err != nil || len(rows) != 1 || rows[0].NodeID != r.binding.NodeID || rows[0].State != item.Binding.State ||
			rows[0].ProbeStatus != status || rows[0].ProbedAt != item.ProbedAt {
			t.Fatal("batch status disagrees with detail", rows, err)
		}
	}
	r.observe(t, first)
	checkProbe("")
	if d, err := r.svc.Detail(reader, api.NodeRef{ID: r.binding.NodeID}); err != nil || d.ReferenceReady {
		t.Fatal("reference transferred to reader", err)
	}
	if d, err := r.svc.Detail(r.actor, api.NodeRef{ID: r.binding.NodeID}); err != nil || !d.ReferenceReady {
		t.Fatal("own reference unavailable", err)
	}
	if _, err := r.svc.Review(r.actor, api.SSHReview{Change: api.SSHChange{SSHRef: r.binding.SSHRef,
		Action: "configure", Config: r.config}, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted duplicate configuration", err)
	}
	if _, err := r.svc.Probe(r.actor, r.binding.SSHRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("untrusted", err)
	}
	trust := api.SSHChange{Action: "trust", Identity: r.binding.Observed, SSHRef: r.binding.SSHRef}
	if _, err := r.svc.Review(reader, api.SSHReview{Change: trust}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader could trust", err)
	}
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: trust}); err == nil {
		t.Fatal("trusted without confirming fingerprint")
	}
	ack, err := r.svc.Review(r.actor, api.SSHReview{Change: trust})
	if err != nil {
		t.Fatal(err)
	}
	// The configuration form defaults to key authentication. Trust may only
	// carry the observed identity, even with a valid impact ticket.
	extra := trust
	extra.Config.Method = "key"
	if _, err := r.svc.Review(r.actor, api.SSHReview{Change: extra}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("review accepted configuration during host verification", err)
	}
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: extra, Token: ack.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("apply accepted configuration during host verification", err)
	}
	r.applySSH(t, trust)
	if _, err := r.svc.Collect(r.actor, r.binding.SSHRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("collection before an authenticated probe", err)
	}
	if _, err := r.svc.Review(r.actor, api.SSHReview{Change: trust, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale trust request", err)
	}
	if _, err := r.svc.Probe(reader, r.binding.SSHRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reused another member's credential", err)
	}
	if attempts.Load() != 0 {
		t.Fatal("early password use")
	}
	r.probe(t, "connected")
	checkProbe("connected")
	if err := r.svc.Run(r.actor, "ssh.test", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, err := r.svc.Freeze(ctx, tx, a, r.binding.NodeID)
		return err
	}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("probe or collection grant admitted a command", err)
	}
	next := rand.Text()
	second := rotate(next)
	r.probe(t, "changed")
	checkProbe("changed")
	if r.binding.Observed.Fingerprint != second || r.binding.Trusted.Fingerprint != first || attempts.Load() != 1 {
		t.Fatal("unsafe host change")
	}
	if _, err := r.svc.Probe(r.actor, r.binding.SSHRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed pin", err)
	}
	replacement := api.SSHChange{Action: "trust", Identity: r.binding.Observed, SSHRef: r.binding.SSHRef}
	if ticket, err := r.svc.Review(r.actor, api.SSHReview{Change: replacement}); err == nil || ticket.Token != "" {
		t.Fatal("changed pin without identity")
	}
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: replacement, Token: ack.Token}); err == nil {
		t.Fatal("used first trust to replace a pin")
	}
	forged := replacement
	forged.Identity = r.binding.Trusted
	if _, err := r.svc.Review(r.actor, api.SSHReview{Change: forged, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("password substituted for fingerprint comparison", err)
	}
	r.applySSH(t, replacement)
	checkProbe("")
	r.probe(t, "authentication_failed")
	checkProbe("authentication_failed")
	old := r.binding
	r.changeSecret(t, api.VaultChange{Action: "rotate"}, next)
	if d, err := r.svc.Detail(r.actor, api.NodeRef{ID: old.NodeID}); err != nil || !d.StaleCredential ||
		d.ProbeStatus != "" || d.ProbedAt != 0 || d.ReferenceReady || len(d.Probes) != 0 {
		t.Fatal("kept verification after rotation", err)
	}
	if rows, err := r.svc.Statuses(reader); err != nil || len(rows) != 1 || rows[0].ProbeStatus != "" ||
		rows[0].ProbedAt != 0 || rows[0].State != "credential_expired" || rows[0].ProbeRevision != 0 || rows[0].Login != "" {
		t.Fatal("list kept verification after rotation", err)
	}
	if _, err := r.svc.Probe(r.actor, old.SSHRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old version", err)
	}
	r.attach(t)
	checkProbe("")
	if _, err := r.svc.Probe(r.actor, old.SSHRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("old snapshot", err)
	}
	r.probe(t, "connected")
	detail, err := r.svc.Detail(reader, api.NodeRef{ID: old.NodeID})
	if err != nil || len(detail.History) != 6 || detail.Binding.Version != 2 || attempts.Load() != 3 || channels.Load() != 0 {
		t.Fatal("history or unexpected session", err, len(detail.History), attempts.Load(), channels.Load())
	}
	data, _ := json.Marshal(detail)
	if bytes.Contains(data, []byte(password)) || bytes.Contains(data, []byte(next)) {
		t.Fatal("credential leaked")
	}
	if _, err := r.svc.Collect(reader, r.binding.SSHRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reader could collect", err)
	}
	collected, err := r.svc.Collect(r.actor, r.binding.SSHRef)
	if err != nil || collected.Status != "session_denied" || collected.SampledAt != 0 || attempts.Load() != 4 || channels.Load() != 1 {
		t.Fatal("a successful probe is not a successful collection", collected, err)
	}
	if d, err := r.svc.Detail(r.actor, api.NodeRef{ID: old.NodeID}); err != nil || d.ProbeStatus != "connected" ||
		d.Sample != nil || d.Collection == nil || *d.Collection != collected {
		t.Fatal("last probe or collection status", err)
	}
	if rows, err := r.svc.Statuses(reader); err != nil || len(rows) != 1 || rows[0].Collection != nil {
		t.Fatal("reader received collection metadata", err)
	}
	node, err := nodeService(r.roleLab).Detail(r.actor, api.NodeRef{ID: old.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	node.Endpoints[0].Port++
	change := api.NodeChange{Action: "update", ID: node.ID, Revision: node.Revision, Name: node.Name, TypeID: node.TypeID, Version: node.Version, Endpoints: node.Endpoints}
	nodeAck, err := nodeService(r.roleLab).Review(r.actor, api.NodeReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := nodeService(r.roleLab).Save(r.actor, api.SaveNode{Change: change, Token: nodeAck.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Probe(r.actor, r.binding.SSHRef); !errors.Is(err, access.ErrConflict) {
		t.Fatal("moved node", err)
	}
	checkProbe("")

	// Neither a node edit nor reconfiguration may downgrade key replacement
	// to first trust. Restore the original loopback address, then observe.
	change.Revision++
	change.Endpoints[0].Port--
	nodeAck, err = nodeService(r.roleLab).Review(r.actor, api.NodeReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := nodeService(r.roleLab).Save(r.actor, api.SaveNode{Change: change, Token: nodeAck.Token})
	if err != nil {
		t.Fatal(err)
	}
	r.binding.NodeRevision = moved.Revision
	r.applySSH(t, api.SSHChange{Action: "configure", Config: r.config})
	if r.binding.State != "unverified" || r.binding.Trusted.Fingerprint != second {
		t.Fatal("previous pin lost on reconfiguration")
	}
	r.observe(t, second)
	stale := api.SSHChange{Action: "trust", Identity: r.binding.Observed, SSHRef: r.binding.SSHRef}
	pending, err := r.svc.Review(r.actor, api.SSHReview{Change: stale})
	if err != nil {
		t.Fatal(err)
	}
	third := rotate(next)
	seen, err := r.svc.Observe(r.actor, r.binding.SSHRef)
	if err != nil || seen.Status != "changed" || seen.Binding.Observed.Fingerprint != third {
		t.Fatal("wrong risk after reconfiguration", err)
	}
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: stale, Token: pending.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("trusted an old observation", err)
	}
	last := api.SSHChange{Action: "trust", Identity: seen.Binding.Observed, SSHRef: seen.Binding.SSHRef}
	if ticket, err := r.svc.Review(r.actor, api.SSHReview{Change: last}); err == nil || ticket.Token != "" {
		t.Fatal("reconfigured pin without identity")
	}
	if _, err := r.svc.Probe(r.actor, seen.Binding.SSHRef); !errors.Is(err, access.ErrConflict) || attempts.Load() != 4 || channels.Load() != 1 {
		t.Fatal("authenticated before verifying the new pin", err)
	}
}

func TestHostSSHProbeHistory(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	r := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect")
	_, viewer, _ := r.operator(t, "viewer", "nodes.read", "ssh.read")
	r.observe(t, pin)
	if rows, err := r.svc.Statuses(r.actor); err != nil || len(rows) != 1 || rows[0].ProbeRevision != 0 {
		t.Fatal("probe of untrusted host offered", err)
	}
	r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})
	rows, err := r.svc.Statuses(r.actor)
	if err != nil || len(rows) != 1 || rows[0].ProbeRevision != r.binding.Revision ||
		rows[0].Login != "operator" || rows[0].Address != addr {
		t.Fatal("incorrect list target", err)
	}
	if rows, err := r.svc.Statuses(viewer); err != nil || len(rows) != 1 || rows[0].ProbeRevision != 0 {
		t.Fatal("read-only account offered probe", err)
	}
	if _, err := r.svc.Probe(viewer, r.binding.SSHRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only probe", err)
	}
	for range 21 {
		r.probe(t, "connected")
	}
	d, err := r.svc.Detail(viewer, api.NodeRef{ID: r.binding.NodeID})
	if err != nil || len(d.Probes) != 20 || d.Probes[0].At != d.ProbedAt {
		t.Fatal("wrong probe window", err, len(d.Probes))
	}
	for i, record := range d.Probes {
		if record.Status != "connected" || record.At <= 0 || i > 0 && record.At > d.Probes[i-1].At {
			t.Fatal("probe ordering", i, record)
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil || bytes.Contains(raw, []byte(password)) || bytes.Contains(raw, []byte(pin)) ||
		bytes.Contains(raw, []byte(r.credential.ID)) {
		t.Fatal("exposed credential or host key in summary", err)
	}
	ref := api.NodeRef{ID: r.binding.NodeID}
	r.now = r.now.Add(time.Minute)
	c, err := r.svc.Collect(r.actor, r.binding.SSHRef)
	if err != nil || c.Status != "partial" {
		t.Fatal("collection", err)
	}
	r.now = r.now.Add(time.Minute)
	r.probe(t, "connected")
	d, err = r.svc.Detail(r.actor, ref)
	if err != nil || len(d.Probes) != 20 || d.Probes[0].SampledAt != c.SampledAt || d.Probes[0].At <= c.SampledAt ||
		d.Probes[0].Usage == nil || d.Probes[0].Usage.Disk == nil || *d.Probes[0].Usage.Disk != 60 ||
		d.Probes[1].SampledAt != 0 || d.Probes[1].Usage != nil {
		t.Fatal("test did not match the last prior sample", err, d.Probes)
	}
	d, err = r.svc.Detail(viewer, ref)
	if err != nil || len(d.Probes) == 0 || d.Probes[0].Usage != nil || d.Probes[0].SampledAt != 0 {
		t.Fatal("collection shown to a read-only member", err)
	}
	r.now = r.now.Add(4 * time.Minute)
	r.probe(t, "connected")
	d, err = r.svc.Detail(r.actor, ref)
	if err != nil || len(d.Probes) < 2 || d.Probes[0].Usage != nil || d.Probes[1].SampledAt != c.SampledAt {
		t.Fatal("matched stale sample", err)
	}
	// Retiring the historical measurement must also retire its association.
	err = r.svc.Run(r.actor, "ssh.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM ssh_metric_samples WHERE space_id=? AND node_id=?", a.Space, ref.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if d, err = r.svc.Detail(r.actor, ref); err != nil || len(d.Probes) < 2 || d.Probes[1].Usage != nil || d.Probes[1].SampledAt != 0 {
		t.Fatal("test log retained deleted resource history", err)
	}
}

func TestHostSSHSetupAndReplacement(t *testing.T) {
	r := setupSSH(t, "127.0.0.1:2201", "runner", rand.Text())
	inv := nodeService(r.roleLab)
	node, err := inv.Detail(r.actor, api.NodeRef{ID: r.binding.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	created, err := inv.Save(r.actor, api.SaveNode{Change: api.NodeChange{
		Action: "create", Name: "第二台", TypeID: node.TypeID, Version: node.Version,
		Endpoints: []api.NodeEndpoint{{Label: "SSH", Transport: "ssh", Host: "127.0.0.1", Port: 2202, Capabilities: []string{}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	server, err := inv.Detail(r.actor, api.NodeRef{ID: created.ID})
	if err != nil {
		t.Fatal(err)
	}
	setup := api.SSHChange{SSHRef: api.SSHRef{NodeID: server.ID, NodeRevision: server.Revision}, Action: "configure", Config: r.config}
	setup.Config.EndpointID = server.Endpoints[0].ID
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: setup}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unassigned endpoint", err)
	}
	r.changeSecret(t, api.VaultChange{Action: "attach", Kind: "connection", Target: setup.Config.EndpointID, MemberID: r.user.ID}, "")
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: setup, Token: "invalid"}); err == nil {
		t.Fatal("ignored old client ticket")
	}
	attempts := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := r.svc.Apply(r.actor, api.SSHApply{Change: setup})
			attempts <- err
		}()
	}
	for range 2 {
		if err := <-attempts; err != nil && !errors.Is(err, access.ErrConflict) {
			t.Fatal(err)
		}
	}
	detail, err := r.svc.Detail(r.actor, api.NodeRef{ID: server.ID})
	if err != nil || len(detail.History) != 1 || detail.Binding.State != "unverified" || detail.Binding.Revision != 1 {
		t.Fatal("first save did not produce exactly one unverified binding", err)
	}
	change := setup
	change.SSHRef = detail.Binding.SSHRef
	if _, err := r.svc.Review(r.actor, api.SSHReview{Change: change}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reviewed a no-op", err)
	}
	change.Config.User = "worker"
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: change}); err == nil {
		t.Fatal("changed login without acknowledgment")
	}
	ticket, err := r.svc.Review(r.actor, api.SSHReview{Change: change})
	if err != nil {
		t.Fatal(err)
	}
	alternate := change
	alternate.Config.Method = "key"
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: alternate, Token: ticket.Token}); err == nil {
		t.Fatal("changed authentication method after review")
	}
	refs, err := r.secrets.References(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		if ref.Target == setup.Config.EndpointID {
			r.changeSecret(t, api.VaultChange{Action: "withdraw", ReferenceID: ref.ReferenceID}, "")
		}
	}
	if _, err := r.svc.Apply(r.actor, api.SSHApply{Change: change, Token: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("used a withdrawn reference", err)
	}
	final, err := r.svc.Detail(r.actor, api.NodeRef{ID: server.ID})
	if err != nil || final.Binding != detail.Binding || len(final.History) != 1 {
		t.Fatal("failed request changed binding", err)
	}
}

func TestOptInHostWithVault(t *testing.T) {
	addr := os.Getenv("MATRESTRA_TEST_SSH_ADDRESS")
	if addr == "" {
		t.Skip("no explicitly configured host")
	}
	r := setupSSH(t, addr, os.Getenv("MATRESTRA_TEST_SSH_USER"), os.Getenv("MATRESTRA_TEST_SSH_PASSWORD"))
	r.observe(t, os.Getenv("MATRESTRA_TEST_SSH_PIN"))
	r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})
	r.probe(t, "connected")
}
