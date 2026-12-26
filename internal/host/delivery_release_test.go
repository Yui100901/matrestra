//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (b *buildLab) runRelease(t *testing.T, reviewer context.Context, in api.ReleaseInput, want string) api.ReleaseDetail {
	t.Helper()
	draft := b.previewRelease(t, in)
	requested := b.transitionRelease(t, b.actor, draft, "request")
	self := api.ReleaseCommand{ReleaseRef: requested.ReleaseRef, Action: "approve", Comment: "尝试自批"}
	if _, err := b.svc.ReviewRelease(b.actor, api.ReleaseReview{Change: self, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("applicant could approve", err)
	}
	approved := b.transitionRelease(t, reviewer, requested, "approve")
	execute := api.ReleaseCommand{ReleaseRef: approved.ReleaseRef, Action: "execute"}
	if _, err := b.svc.ReviewRelease(reviewer, api.ReleaseReview{Change: execute, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("approver could execute", err)
	}
	start := b.transitionRelease(t, b.actor, approved, "execute")
	t.Log("denied self-approval and substitute execution", start.ID)
	if start.JobID == "" || start.Executor != start.Applicant || start.Executor == start.Approver {
		t.Fatal("unverified release", start.State)
	}
	b.worker.Cycle(t.Context())
	end, err := b.svc.ReleaseDetail(reviewer, start.ReleaseRef)
	if err != nil || end.State != want || len(end.Events) != 4+len(in.Targets) || len(end.Checks) == 0 {
		t.Fatal("production", err, end.State, end.Events)
	}
	t.Log("release", end.ID, "applicant", end.Applicant, "approver", end.Approver, "job", end.JobID, "artifact", end.ArtifactID, "restores", end.RestoreID)
	for _, e := range end.Events {
		t.Log("audit", end.ID+"."+e.ID, e.At, e.Action, e.Detail)
	}
	for _, d := range end.Targets {
		t.Log("target", d.ID, d.Status, d.Phase, d.Before.Slot, d.After.Slot, d.After.Digest)
	}
	return end
}

func TestOptInP4Release(t *testing.T) {
	b := newBuildLab(t, []string{"build", "test", "prod1", "prod2"}, "delivery.artifacts", "delivery.deploy", "delivery.targets", "delivery.request", "delivery.execute", "delivery.rollback")
	_, reviewer, _ := b.operator(t, "reviewer", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	b.policy("prod1", "production", "/usr/local/bin/check-release")
	b.policy("prod2", "production", "/usr/local/bin/check-release")
	service := "app" + strings.ToLower(rand.Text())
	one, two := b.target(t, "prod1", service), b.target(t, "prod2", service)
	p := b.profile(t, api.BuildProfile{Name: "生产样例", Products: []api.BuildProduct{{Name: "app", Kind: "file", Path: "app"}}, Script: "cp src/demo.txt app"})
	shaA := commitSource(t, b.dir, "A")
	a := b.products(t, p)[0]
	if _, err := b.svc.PreviewDeploy(b.actor, deployInput(one, a)); !errors.Is(err, access.ErrDenied) {
		t.Fatal("test path reached production", err)
	}
	first := b.runRelease(t, reviewer, releaseInput(a.ID, "", one, two), "success")
	if a.Pins[0].Commit != shaA || !first.Targets[1].Healthy || b.readCurrent(t, "prod1", service, "") != "A" || b.readCurrent(t, "prod2", service, "") != "A" {
		t.Fatal("first release")
	}
	shaB := commitSource(t, b.dir, "B")
	bad := b.products(t, p)[0]
	in := releaseInput(bad.ID, "", one, two)
	in.DataChange = true
	paused := b.runRelease(t, reviewer, in, "paused")
	if bad.Pins[0].Commit != shaB || !paused.DataChange || paused.Targets[0].Reason != "health_failed" || paused.Targets[1].Phase != "skipped" || b.readCurrent(t, "prod1", service, "") != "B" || b.readCurrent(t, "prod2", service, "") != "A" {
		t.Fatal("batch did not pause")
	}
	if _, err := b.svc.PreviewRelease(b.actor, releaseInput(a.ID, "", one)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("rollback as ordinary release", err)
	}
	if _, err := b.svc.PreviewRelease(b.actor, releaseInput(a.ID, paused.ID, one)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("wrong history", err)
	}
	restored := b.runRelease(t, reviewer, releaseInput(a.ID, first.ID, one), "success")
	d := restored.Targets[0]
	if d.Before.Slot != paused.Targets[0].ID || d.Before.Digest != bad.Digest || d.After.Digest != a.Digest || d.Artifact.BuildID != a.BuildID || d.Artifact.RunID != a.RunID || b.readCurrent(t, "prod1", service, "") != "A" || b.readCurrent(t, "prod2", service, "") != "A" {
		t.Fatal("not restored")
	}
	// A link to a single deployment must retain its historical evidence
	// after a newer release changes the same machine's active slot.
	for _, release := range []api.ReleaseDetail{first, paused, restored} {
		original := release.Targets[0]
		got, err := b.svc.InspectDeployment(b.actor, api.DeployRef{ProjectID: one.ProjectID, ID: original.ID})
		if err != nil || got.ReleaseID != release.ID || got.ID != original.ID || got.Artifact.BuildID != original.Artifact.BuildID ||
			got.Target.Fingerprint != b.machines["prod1"].binding.Trusted.Fingerprint || got.Target.PolicyRevision != one.PolicyRevision ||
			got.Before != original.Before || got.After != original.After || got.Status != original.Status || got.Reason != original.Reason {
			t.Fatal("single deployment lost original release evidence", original.ID, err)
		}
	}
	t.Log("commits", shaA, shaB, "builds", a.BuildID, bad.BuildID, "rollback build", d.Artifact.BuildID)
}
