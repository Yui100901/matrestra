//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/ssh"
)

type retryLab struct {
	*transferLab
	g             *graphs.Service
	batch         api.GraphRun
	second        api.DeployTarget
	target, fault string
	ref           api.DeployRetryRef
	slots         map[string]api.DeployBaseline
	writes        []string
}

func newRetryLab(t *testing.T, stage, fault string) *retryLab {
	t.Helper()
	return retryLabForService(t, stage, fault, "app")
}

func retryLabForService(t *testing.T, stage, fault, service string, setup ...func(*retryLab, *api.GraphDraft)) *retryLab {
	t.Helper()
	h := newTransfers(t, stage, "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "delivery.execute", "projects.manage", "projects.automate", "ssh.use", "ssh.read", "catalog.read", "nodes.read", "vault.use")
	g := graphService(t, h.roleLab)
	g.CheckProject = h.service.CheckGraphProject
	h.svc.Graph = g
	if err := g.Install(graphs.Provider{Spec: domain.Deploy(), Handler: deployStep{h.svc}}); err != nil {
		t.Fatal(err)
	}
	g.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error(err) }
	r := &retryLab{transferLab: h, g: g, fault: fault, slots: map[string]api.DeployBaseline{}}
	other := h.svc.Hosts[0]
	other.Fingerprint = "SHA256:" + strings.Repeat("B", 43)
	h.svc.Hosts = append(h.svc.Hosts, other)
	freeze, connect := h.svc.Freeze, h.svc.Connect
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		if id == "second" {
			v.Binding.Trusted.Fingerprint = other.Fingerprint
		}
		return v, err
	}
	h.svc.Connect = func(ctx context.Context, a access.Subject, v remote.Target, guard func(context.Context, *sql.Tx) error, send func(*ssh.Client) error) error {
		r.target = v.Binding.NodeID
		return connect(ctx, a, v, guard, send)
	}
	h.svc.Transfer = r.remote
	c := h.target.DeployConfig
	c.Service = service
	c.ID, c.Revision, c.Name, c.Machine.Target, c.Machine.Reference = "", 0, "应用二号机", "second", "host2"
	var err error
	r.second, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	d := deploymentChain(h.target, r.second)
	for _, configure := range setup {
		configure(r, &d)
	}
	in := api.SaveGraph{Name: "双机分批发布", ProjectID: c.ProjectID, Draft: d}
	saved, err := g.Save(h.actor, in)
	if err != nil {
		t.Fatal(err)
	}
	in.ID, in.Revision, in.ProjectID = saved.ID, saved.Revision, ""
	preview, err := g.Preview(h.actor, in)
	if err != nil || preview.Plan == nil {
		t.Fatal(err, preview.Issues)
	}
	graph, err := g.Publish(h.actor, api.PublishGraph{ID: saved.ID, Revision: saved.Revision, Digest: preview.Plan.Digest})
	if err != nil {
		t.Fatal(err)
	}
	r.batch, err = g.Start(h.actor, api.StartGraph{GraphRef: api.GraphRef{ID: saved.ID, Version: graph.Version}, Key: rand.Text(), Entry: "entry", Inputs: []api.GraphValue{{Name: "file", Value: h.file.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	got := r.progress(t, r.batch.ID)
	if len(got.Attempts) != 2 || got.Attempts[0].Status != "success" || got.Attempts[1].Node != "deploy2" {
		t.Fatal("initial rollout", got)
	}
	r.ref = api.DeployRetryRef{RunID: r.batch.ID, Operation: got.Attempts[1].Operation}
	r.writes = nil
	return r
}

func (r *retryLab) remote(session sshexec.Session, v relay.Transfer) (relay.Receipt, error) {
	h := r.transferLab
	h.state = r.slots[r.target]
	if h.state.Platform == "" {
		h.state.Platform = "linux/amd64"
	}
	if v.Action == "stage" || v.Action == "activate" {
		r.writes = append(r.writes, r.target+"."+v.Action)
	}
	if v.Action == "stage" && r.target == "second" {
		switch r.fault {
		case "lost":
			return relay.Receipt{}, errors.New("lost stage receipt")
		case "aborted":
			return relay.Receipt{State: "aborted", Reason: "target_full", Actual: h.state}, nil
		}
	}
	rep, err := h.remote(session, v)
	r.slots[r.target] = h.state
	if v.Action == "activate" && r.target == "second" && r.fault == "health" {
		rep.State = "unhealthy"
	}
	return rep, err
}

func (r *retryLab) progress(t *testing.T, id string) api.RunDetail {
	t.Helper()
	for range 6 {
		r.worker.Cycle(t.Context())
	}
	v, err := r.g.Progress(r.actor, api.RunRef{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (r *retryLab) review(t *testing.T) api.DeployRetryApply {
	t.Helper()
	p, err := r.g.RetryPreview(r.actor, r.ref)
	if err != nil || p.Node != "deploy2" || p.Batch != r.batch.ID || p.Previous.Artifact.ID != r.file.ID || p.Previous.Target != r.second || p.Previous.ID != r.ref.Operation {
		t.Fatal("retry preview", err, p)
	}
	ticket, err := r.g.RetryReview(r.actor, r.ref)
	if err != nil || ticket.Token == "" {
		t.Fatal("review", err)
	}
	return api.DeployRetryApply{Ref: r.ref, Token: ticket.Token}
}

func TestSingleDeployRetry(t *testing.T) {
	for _, stage := range []string{"test", "production"} {
		t.Run(stage, func(t *testing.T) {
			h := newRetryLab(t, stage, "aborted")
			start := h.progress(t, h.batch.ID)
			if start.Attempts[0].RetryCandidate || !start.Attempts[1].RetryCandidate {
				t.Fatal(start.Attempts)
			}
			if _, err := h.g.RetryPreview(h.actor, api.DeployRetryRef{RunID: h.batch.ID, Operation: start.Attempts[0].Operation}); err == nil {
				t.Fatal("successful member")
			}
			first, other := h.review(t), h.review(t)
			if _, err := h.g.RetryDeploy(h.actor, api.DeployRetryApply{Ref: h.ref}); err == nil {
				t.Fatal("no confirmation")
			}
			h.fault = "health"
			next, err := h.g.RetryDeploy(h.actor, first)
			if err != nil || next.Parent != h.batch.ID || next.Source != "DEPLOY_RETRY" || next.Cause != h.batch.Cause || next.InputDigest != h.batch.InputDigest || next.Version != h.batch.Version {
				t.Fatal("retry run", next, err)
			}
			if _, err := h.g.RetryDeploy(h.actor, other); err == nil {
				t.Fatal("duplicate successor")
			}
			failed := h.progress(t, next.ID)
			if failed.Run.Status != "failed" || failed.RetryOf == nil || *failed.RetryOf != h.ref || len(failed.Attempts) != 1 || !failed.Attempts[0].RetryCandidate {
				t.Fatal("lost retry receipt", failed)
			}
			original := h.progress(t, h.batch.ID)
			if original.Run.Status != "failed" || original.Attempts[1].RetryRunID != next.ID || original.Attempts[1].RetryCandidate {
				t.Fatal("changed parent", original)
			}
			h.ref = api.DeployRetryRef{RunID: next.ID, Operation: failed.Attempts[0].Operation}
			h.fault = ""
			last, err := h.g.RetryDeploy(h.actor, h.review(t))
			if err != nil {
				t.Fatal(err)
			}
			done := h.progress(t, last.ID)
			if done.Run.Parent != h.batch.ID || done.Run.Status != "success" || len(done.Steps) != 1 || len(done.Attempts) != 1 || done.Attempts[0].Node != "deploy2" || done.RetryOf == nil || *done.RetryOf != h.ref {
				t.Fatal("wrong successor", done)
			}
			if !slices.Equal(h.writes, []string{"second.stage", "second.activate", "second.stage", "second.activate"}) || h.slots["remote"].Slot != start.Attempts[0].Operation {
				t.Fatal("replayed a sibling", h.writes)
			}
			v, err := h.svc.InspectDeployment(h.actor, api.DeployRef{ID: done.Attempts[0].Operation, ProjectID: h.file.ProjectID})
			if err != nil || !v.Healthy || v.Artifact.ID != h.file.ID || v.Before.Slot != h.ref.Operation || v.Target != h.second {
				t.Fatal("wrong release", err, v)
			}
			// Even with identical timestamps, instance history must retain the
			// failed activation between the initial abort and the successful retry.
			page, err := h.svc.Deployments(h.actor, api.DeploymentQuery{ProjectID: h.file.ProjectID, TargetID: h.second.ID, Revision: h.second.Revision})
			if err != nil || page.More || len(page.Items) != 3 || page.Items[0].ID != v.ID ||
				page.Items[1].ID != v.Before.Slot || page.Items[1].Reason != "health_failed" || page.Items[1].After != v.Before ||
				page.Items[2].ID != start.Attempts[1].Operation || page.Items[2].Phase != "aborted" {
				t.Fatal("lost per-instance retry evidence", len(page.Items), err)
			}
			history, err := h.g.HistoryPage(h.actor, api.GraphHistoryFilter{ID: h.batch.GraphID, Parent: h.batch.ID})
			if err != nil || len(history.Items) != 2 {
				t.Fatal("batch linkage", history, err)
			}
		})
	}
}

func TestSingleDeployRetryGuards(t *testing.T) {
	t.Run("distinct services in one graph", func(t *testing.T) {
		h := retryLabForService(t, "test", "aborted", "different")
		if v := h.progress(t, h.batch.ID); v.Attempts[1].RetryCandidate {
			t.Fatal("unrelated service offered as a batch")
		}
		if _, err := h.g.RetryPreview(h.actor, h.ref); err == nil {
			t.Fatal("unrelated service counted as batch peer")
		}
	})
	t.Run("permission revoked after enqueue", func(t *testing.T) {
		h := newRetryLab(t, "production", "aborted")
		run, err := h.g.RetryDeploy(h.actor, h.review(t))
		if err != nil {
			t.Fatal(err)
		}
		h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
		v := h.progress(t, run.ID)
		if v.Run.Status == "success" || len(h.writes) > 0 || len(v.Attempts) != 1 || v.Attempts[0].RetryCandidate {
			t.Fatal("unauthorized retry", v, h.writes)
		}
	})
	for _, effect := range []string{"permissions", "changed target", "physical state", "newer deployment", "new publication", "changed commit", "unconfirmed"} {
		t.Run(effect, func(t *testing.T) {
			fault := "aborted"
			if effect == "unconfirmed" {
				fault = "lost"
			}
			h := newRetryLab(t, "test", fault)
			if effect == "unconfirmed" {
				if v := h.progress(t, h.batch.ID); v.Run.Status != "review" || v.Attempts[1].RetryCandidate {
					t.Fatal("lost receipt presented as failed", v)
				}
				if _, err := h.g.RetryPreview(h.actor, h.ref); err == nil {
					t.Fatal("unknown effect")
				}
				ref := api.DeployRef{ID: h.ref.Operation, ProjectID: h.file.ProjectID}
				ticket, err := h.svc.ReviewReconcile(h.actor, api.DeployReview{Ref: ref})
				if err != nil {
					t.Fatal(err)
				}
				actual, err := h.svc.Reconcile(h.actor, api.DeployApply{Ref: ref, Token: ticket.Token})
				if err != nil || actual.Status != "failed" || actual.Phase != "aborted" {
					t.Fatal(actual, err)
				}
				if _, err := h.g.RetryPreview(h.actor, h.ref); err == nil {
					t.Fatal("coordinator still in review")
				}
				if err = h.bus.Reconcile(t.Context(), work.Pending{Kind: "job", ID: h.ref.Operation}, true); err != nil {
					t.Fatal(err)
				}
				if err = h.g.Abandon(h.actor, api.RunRef{ID: h.batch.ID}); err != nil {
					t.Fatal(err)
				}
				if _, err = h.g.RetryPreview(h.actor, h.ref); err != nil {
					t.Fatal("confirmed abort", err)
				}
				return
			}
			in := h.review(t)
			switch effect {
			case "permissions":
				h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
			case "changed target":
				config := h.second.DeployConfig
				config.Name = "renamed"
				ticket, err := h.svc.ReviewTarget(h.actor, api.TargetReview{Config: config})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: config, Token: ticket.Token}); err != nil {
					t.Fatal(err)
				}
			case "physical state":
				h.slots["second"] = api.DeployBaseline{Slot: "different", Platform: "linux/amd64"}
				run, err := h.g.RetryDeploy(h.actor, in)
				if err != nil {
					t.Fatal(err)
				}
				v := h.progress(t, run.ID)
				if v.Run.Status == "success" || len(h.writes) != 0 {
					t.Fatal("remote drift", v, h.writes)
				}
				return
			case "newer deployment":
				// A second abort leaves the same live slot, but this earlier
				// failure must never be eligible to overtake it.
				next, err := h.g.Start(h.actor, api.StartGraph{GraphRef: api.GraphRef{ID: h.batch.GraphID, Version: h.batch.Version},
					Key: rand.Text(), Entry: "entry", Inputs: []api.GraphValue{{Name: "file", Value: h.file.ID}}})
				if err != nil {
					t.Fatal(err)
				}
				if got := h.progress(t, next.ID); got.Run.Status != "failed" || len(got.Attempts) != 2 {
					t.Fatal(got)
				}
				h.writes = nil
			case "new publication":
				record, err := h.g.Detail(h.actor, api.GraphRef{ID: h.batch.GraphID})
				if err != nil {
					t.Fatal(err)
				}
				change := api.SaveGraph{ID: record.ID, Revision: record.Revision, Name: "changed", Draft: record.Draft}
				saved, err := h.g.Save(h.actor, change)
				if err != nil {
					t.Fatal(err)
				}
				change.Revision = saved.Revision
				preview, err := h.g.Preview(h.actor, change)
				if err != nil || preview.Plan == nil {
					t.Fatal(err)
				}
				if _, err = h.g.Publish(h.actor, api.PublishGraph{ID: record.ID, Revision: saved.Revision, Digest: preview.Plan.Digest}); err != nil {
					t.Fatal(err)
				}
			case "changed commit":
				if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
					_, err := tx.ExecContext(ctx, `UPDATE delivery_artifacts SET metadata=CAST(json_set(CAST(metadata AS TEXT),'$.pins',json('[{"alias":"web","commit":"changed"}]')) AS BLOB) WHERE space_id=? AND id=?`, h.space, h.file.ID)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := h.g.RetryDeploy(h.actor, in); err == nil || len(h.writes) != 0 {
				t.Fatal("accepted stale confirmation", err, h.writes)
			}
			if _, err := h.g.RetryPreview(h.actor, h.ref); err == nil {
				t.Fatal("accepted stale preview")
			}
		})
	}
}
