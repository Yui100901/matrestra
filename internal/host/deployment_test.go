package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/ssh"
)

type transferLab struct {
	*deliveryLab
	space           string
	state           api.DeployBaseline
	target          api.DeployTarget
	file            api.ArtifactRef
	worker          *work.Worker
	sends, switches int
	interrupt       string
}

func newTransfers(t *testing.T, stage string, extra ...string) *transferLab {
	t.Helper()
	h := newDelivery(t, append([]string{"delivery.artifacts", "delivery.targets", "delivery.deploy", "delivery.reconcile"}, extra...)...)
	return prepareTransfers(t, h, stage)
}

func prepareTransfers(t *testing.T, h *deliveryLab, stage string) *transferLab {
	t.Helper()
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	s := h.svc
	lab := &transferLab{deliveryLab: h, space: me.Space.ID, state: api.DeployBaseline{Platform: "linux/amd64"}, worker: work.NewWorker(h.bus)}
	lab.file = h.seedArtifact(t, lab.space, 0)
	pin := "SHA256:" + strings.Repeat("A", 43)
	s.Hosts = []domain.Host{{Space: lab.space, User: "ci", Fingerprint: pin, Root: "/srv/releases", Stage: stage, Revision: 1, Probe: "/usr/bin/check"}}
	s.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return nil }
	s.Freeze = func(_ context.Context, _ *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		return remote.Target{Binding: api.SSHBinding{SSHConfig: api.SSHConfig{User: "ci", Version: 1}, SSHRef: api.SSHRef{NodeID: id}, Trusted: api.SSHIdentity{Fingerprint: pin}}, Reference: api.VaultUse{ReferenceID: "credential-" + a.Member, Version: 1}}, nil
	}
	s.Connect = func(ctx context.Context, _ access.Subject, _ remote.Target, check func(context.Context, *sql.Tx) error, send func(*ssh.Client) error) error {
		if err := h.db.Write(ctx, check); err != nil {
			return err
		}
		return send(nil)
	}
	s.Transfer = lab.remote
	c := api.DeployConfig{ProjectID: h.set.ProjectID, Name: "服务", Service: "app", Machine: api.ProjectUse{ProjectID: h.set.ProjectID, Environment: "prod", Reference: "host", Target: "remote", Purpose: "AUTOMATE", Field: "summary"}}
	lab.target, err = s.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	s.Register(lab.worker)
	return lab
}
func (h *transferLab) remote(_ sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
	reply := relay.Receipt{State: "observed", Actual: h.state}
	if r.Action == h.interrupt {
		h.now = h.now.Add(2 * time.Second)
	}
	switch r.Action {
	case "stage":
		h.sends++
		reply.State = "staged"
	case "activate":
		h.switches++
		h.state = r.Expected
		reply.State = "healthy"
		reply.Actual = h.state
	case "reconcile":
		reply.State = "aborted"
		if h.state == r.Expected {
			reply.State = "healthy"
		}
	}
	return reply, nil
}
func (h *transferLab) input() api.DeployInput {
	return api.DeployInput{ProjectID: h.file.ProjectID, TargetID: h.target.ID, Revision: h.target.Revision, ArtifactID: h.file.ID}
}
func (h *transferLab) enqueue(t *testing.T) api.DeployRef {
	t.Helper()
	v, err := h.svc.PreviewDeploy(h.actor, h.input())
	if err != nil {
		t.Fatal(err)
	}
	ref := api.DeployRef{ProjectID: h.file.ProjectID, ID: v.ID}
	c, err := h.svc.ReviewDeploy(h.actor, api.DeployReview{Ref: ref})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.ApplyDeploy(h.actor, api.DeployApply{Ref: ref, Token: c.Token}); err != nil {
		t.Fatal(err)
	}
	return ref
}

func (h *transferLab) loseReceipt(t *testing.T, action string) api.DeployRef {
	t.Helper()
	h.interrupt = action
	ref := h.enqueue(t)
	j, err := h.bus.Claim(t.Context(), "before", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.svc.ReviewReconcile(h.actor, api.DeployReview{Ref: ref}); err == nil {
		t.Fatal("active worker")
	}
	handle := h.worker.Handlers[work.Route{Module: "delivery", Name: "deploy"}]
	if _, err := handle(t.Context(), j); !errors.Is(err, work.ErrLease) {
		t.Fatal("expired", err)
	}
	restart := work.NewWorker(h.bus)
	h.svc.Register(restart)
	restart.OnError = func(err error) { t.Error(err) }
	restart.Cycle(t.Context())
	v, err := h.svc.InspectDeployment(h.actor, ref)
	if err != nil || v.Status != "review" || v.Reconcile == nil || h.sends != 1 {
		t.Fatal(v.Status, err, h.sends)
	}
	h.interrupt = ""
	return ref
}

func TestDeployLossUsesJournalInsteadOfReplayingWrites(t *testing.T) {
	for _, action := range []string{"stage", "activate"} {
		t.Run(action, func(t *testing.T) {
			h := newTransfers(t, "test")
			ref := h.loseReceipt(t, action)
			var err error
			if _, err = h.svc.PreviewDeploy(h.actor, h.input()); !errors.Is(err, access.ErrConflict) {
				t.Fatal("released lock", err)
			}
			if _, err = h.svc.Reconcile(h.actor, api.DeployApply{Ref: ref}); err == nil {
				t.Fatal("unconfirmed recovery")
			}
			proof, err := h.svc.ReviewReconcile(h.actor, api.DeployReview{Ref: ref})
			if err != nil {
				t.Fatal(err)
			}
			v, err := h.svc.Reconcile(h.actor, api.DeployApply{Ref: ref, Token: proof.Token})
			if _, again := h.svc.Reconcile(h.actor, api.DeployApply{Ref: ref, Token: proof.Token}); again == nil {
				t.Fatal("replayed recovery")
			}
			if err != nil || h.sends != 1 || action == "stage" && (h.switches != 0 || v.Status != "failed") || action == "activate" && (h.switches != 1 || v.Status != "success") {
				t.Fatal(v.Status, err, h.sends, h.switches)
			}
		})
	}
}

func TestDeployPolicyAndPlatform(t *testing.T) {
	h := newTransfers(t, "production")
	if _, err := h.svc.PreviewDeploy(h.actor, h.input()); !errors.Is(err, access.ErrDenied) {
		t.Fatal("production bypass", err)
	}
	h = newTransfers(t, "test")
	h.state.Platform = "linux/arm64"
	if _, err := h.svc.PreviewDeploy(h.actor, h.input()); !errors.Is(err, access.ErrConflict) {
		t.Fatal("platform", err)
	}
	h.state.Platform = "linux/amd64"
	h.state.Slot = "drift"
	if _, err := h.svc.PreviewDeploy(h.actor, h.input()); !errors.Is(err, access.ErrConflict) {
		t.Fatal("drift", err)
	}
	h.state.Slot = ""
	ref := h.enqueue(t)
	h.svc.Hosts[0].Revision++
	h.worker.Cycle(t.Context())
	v, err := h.svc.InspectDeployment(h.actor, ref)
	if err != nil || v.Status != "failed" || h.sends != 0 {
		t.Fatal("policy changed", v.Status, err)
	}
}
