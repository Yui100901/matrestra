//go:build complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

func TestServiceRuntimeContainerBinding(t *testing.T) {
	h := newStagedContainerLab(t, "production", "test", services.Bundle, logs.Bundle)
	grant := h.bind(t, h.user, h.create(t, "collector", "logs.read", "logs.collect", "logs.manage", "logs.create"), domain.Whole)
	s := &stream.Service{Runtime: h.roleLab.runtime(), Providers: map[string]stream.Adapter{}}
	ports := &featurePorts{logs: s}
	ports.shareContainerLogs(h.service)
	ports.deploymentLogs(s)
	source := api.LogSource{Name: "application", Kind: "container", Target: h.source.TargetID, Selector: "name:app",
		ProjectID: h.source.ProjectID, DeploymentID: h.source.TargetID, DeploymentRevision: h.source.Revision}
	set := func(enabled bool) api.RuntimeLocation {
		t.Helper()
		source.Enabled, source.Follow = enabled, enabled
		ticket, err := s.Review(h.actor, api.LogReview{Source: source})
		if err != nil {
			t.Fatal("source review", err)
		}
		source, err = s.Apply(h.actor, api.LogApply{Source: source, Token: ticket.Token})
		if err != nil {
			t.Fatal("source apply", err)
		}
		return api.RuntimeLocation{SourceID: source.ID, SourceRevision: source.Revision, ProjectID: source.ProjectID,
			DeploymentID: source.DeploymentID, DeploymentRevision: source.DeploymentRevision, Name: "app"}
	}
	ref := set(true)
	in := api.ContainerPreview{Target: h.source, ContainerID: strings.Repeat("c", 64), Kind: "restart", Reason: "service restart", Location: &ref}
	if _, err := h.service.Preview(h.actor, in); err == nil {
		t.Fatal("log collection granted restart")
	}
	runtime, _ := enableRestartFixture(t, h)
	// The fixture adds another containers.read grant along with control,
	// changing the collector's pinned grant set. Re-authorize on that set.
	ref = set(true)
	if list, err := s.List(h.actor); err != nil || len(list.Items) != 1 || !list.Items[0].Available {
		t.Fatal("current named source not collectible", err)
	}
	for _, mutate := range []func(*api.RuntimeLocation){
		func(r *api.RuntimeLocation) { r.Name = "app-copy" },
		func(r *api.RuntimeLocation) { r.SourceRevision++ },
		func(r *api.RuntimeLocation) { r.DeploymentRevision++ },
		func(r *api.RuntimeLocation) { r.DeploymentID = h.destination.TargetID },
		func(r *api.RuntimeLocation) { r.ProjectID = "other" },
	} {
		other, bad := ref, in
		mutate(&other)
		bad.Location = &other
		if _, err := h.service.Preview(h.actor, bad); err == nil {
			t.Fatal("accepted different binding", other)
		}
	}
	capture := in
	capture.Kind = "capture"
	if _, err := h.service.Preview(h.actor, capture); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("location on capture", err)
	}
	preview := func() api.ContainerOperation {
		t.Helper()
		v, err := h.service.Preview(h.actor, in)
		if err != nil || v.Name != ref.Name || v.ContainerID != in.ContainerID {
			t.Fatal("control preview", v.Name, err)
		}
		return v
	}
	op := preview()
	change := api.ContainerDecision{ContainerRef: op.ContainerRef, Action: "execute"}
	ticket, err := h.service.Review(h.actor, api.ContainerReview{Change: change, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	set(false)
	if _, err := h.service.Apply(h.actor, api.ContainerApply{Change: change, Token: ticket.Token}); err == nil {
		t.Fatal("disabled source accepted after confirmation")
	}
	ref = set(true)
	if _, err := h.service.PreviewDecision(h.actor, change); err == nil {
		t.Fatal("old preview reused after re-authorization")
	}
	good := h.apply(t, preview(), h.actor, "execute")
	h.worker.Cycle(t.Context())
	if v := h.get(t, good.ID); v.State != "success" || runtime.writes != 1 {
		t.Fatal("reviewed restart", v.State, v.Outcome)
	}
	queued := h.apply(t, preview(), h.actor, "execute")
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	h.worker.Cycle(t.Context())
	if v := h.get(t, queued.ID); v.State != "failed" || runtime.writes != 1 {
		t.Fatal("revoked source dispatched", v.State, runtime.writes)
	}
}

func TestServiceRuntimeUnitRejectedAfterRebind(t *testing.T) {
	requests := make(chan string, 16)
	addr, password, pin := systemHost(t, func(ch ssh.NewChannel) { serveSystemUnits(ch, requests) })
	lab := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.use", "ssh.collect", "ssh.services")
	lab.observe(t, pin)
	lab.applySSH(t, api.SSHChange{Action: "trust", Identity: lab.binding.Observed})
	lab.probe(t, "connected")
	ref := api.RuntimeLocation{SourceID: "source", SourceRevision: 1, DeploymentID: "target", DeploymentRevision: 1, ProjectID: "shop", Name: "orders.service"}
	cmd := api.UnitCommand{NodeID: lab.binding.NodeID, Unit: ref.Name, Action: "restart", Location: &ref}
	if _, err := lab.svc.ServiceReview(lab.actor, cmd); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing log adapter", err)
	}
	current := ref
	lab.svc.CheckLocation = func(_ context.Context, _ *sql.Tx, a access.Subject, r api.RuntimeLocation, kind, target string) error {
		if r != current || a.Member == "" || kind != "journal" || target != cmd.NodeID {
			return access.ErrDenied
		}
		return nil
	}
	other := cmd
	other.Unit = "worker@1.service"
	if _, err := lab.svc.ServiceReview(lab.actor, other); !errors.Is(err, access.ErrDenied) {
		t.Fatal("wrong unit", err)
	}
	ticket, err := lab.svc.ServiceReview(lab.actor, cmd)
	if err != nil {
		t.Fatal(err)
	}
	current.DeploymentRevision++
	if _, err := lab.svc.ServiceControl(lab.actor, api.UnitApply{Command: cmd, Token: ticket.Token}); err == nil || len(requests) != 0 {
		t.Fatal("moved target reached SSH", err, len(requests))
	}
	ref = current
	ticket, err = lab.svc.ServiceReview(lab.actor, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lab.svc.ServiceControl(lab.actor, api.UnitApply{Command: cmd, Token: ticket.Token}); err != nil || len(requests) != 1 || <-requests != "restart\norders.service\n" {
		t.Fatal("reviewed unit", err)
	}
}
