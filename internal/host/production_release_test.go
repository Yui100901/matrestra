package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type approvalLab struct {
	*transferLab
	reviewer   context.Context
	reviewRole api.Binding
}

func newApproval(t *testing.T) *approvalLab {
	t.Helper()
	h := newTransfers(t, "production", "delivery.request", "delivery.execute", "delivery.approve", "delivery.rollback", "projects.automate", "nodes.read", "ssh.read", "ssh.use", "vault.use")
	_, actor, b := h.operator(t, "approver", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve", "delivery.execute")
	h.worker.OnError = func(err error) { t.Error(err) }
	return &approvalLab{h, actor, b}
}
func releaseInput(file, restore string, targets ...api.DeployTarget) api.ReleaseInput {
	in := api.ReleaseInput{ArtifactID: file, RestoreID: restore, ProjectID: targets[0].ProjectID, Reason: "验证发布行为", Risk: "先检查一台，异常暂停"}
	for _, dst := range targets {
		in.Targets = append(in.Targets, api.ReleaseTarget{ID: dst.ID, Revision: dst.Revision})
	}
	return in
}
func (h *deliveryLab) previewRelease(t *testing.T, in api.ReleaseInput) api.ProductionRelease {
	t.Helper()
	r, err := h.svc.PreviewRelease(h.actor, in)
	if err != nil || r.State != "preview" || len(r.Targets) != len(in.Targets) || !slices.Contains(r.Actions, "request") {
		t.Fatal("preview", r.State, r.Actions, err)
	}
	return r.ProductionRelease
}
func (h *deliveryLab) releaseTicket(t *testing.T, actor context.Context, r api.ProductionRelease, action string) api.ReleaseApply {
	t.Helper()
	c := api.ReleaseCommand{ReleaseRef: r.ReleaseRef, Action: action}
	if action == "approve" || action == "reject" {
		c.Comment = "已核对基线与风险"
	}
	if action == "request" {
		return api.ReleaseApply{Change: c}
	}
	review := api.ReleaseReview{Change: c}
	if action == "approve" || action == "execute" {
		review.Proof = operatorProof()
	}
	issue, err := h.svc.ReviewRelease(actor, review)
	if err != nil {
		t.Fatal("confirmation", action, err)
	}
	return api.ReleaseApply{Change: c, Token: issue.Token}
}
func (h *deliveryLab) transitionRelease(t *testing.T, actor context.Context, r api.ProductionRelease, action string) api.ProductionRelease {
	t.Helper()
	v, err := h.svc.ApplyRelease(actor, h.releaseTicket(t, actor, r, action))
	if err != nil || v.Revision != r.Revision+1 {
		t.Fatal(action, err)
	}
	return v
}
func (h *deliveryLab) approvedRelease(t *testing.T, reviewer context.Context, in api.ReleaseInput) api.ProductionRelease {
	t.Helper()
	p := h.previewRelease(t, in)
	r := h.transitionRelease(t, h.actor, p, "request")
	return h.transitionRelease(t, reviewer, r, "approve")
}

func TestProductionReleaseIndependentAndSingleUse(t *testing.T) {
	h := newApproval(t)
	s := h.svc
	in := releaseInput(h.file.ID, "", h.target)
	p := h.previewRelease(t, in)
	if _, err := s.ReleaseDetail(h.reviewer, p.ReleaseRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("private preview", err)
	}
	list, err := s.Releases(h.reviewer, api.ReleaseQuery{ProjectID: p.ProjectID})
	if err != nil || len(list.Items) > 0 || !list.CanDecide || list.CanRequest {
		t.Fatal("access", list, err)
	}
	r := h.transitionRelease(t, h.actor, p, "request")
	if _, err = s.ReviewRelease(h.actor, api.ReleaseReview{Change: api.ReleaseCommand{ReleaseRef: r.ReleaseRef, Action: "approve", Comment: "本人审批"}, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("self approval", err)
	}
	decision := h.releaseTicket(t, h.reviewer, r, "approve")
	altered := decision
	altered.Change.Comment = "更换意见"
	if _, err = s.ApplyRelease(h.reviewer, altered); err == nil {
		t.Fatal("changed decision")
	}
	approved, err := s.ApplyRelease(h.reviewer, decision)
	if err != nil || approved.Applicant == approved.Approver || approved.Decision != "approve" {
		t.Fatal("approval", err)
	}
	if _, err = s.ApplyRelease(h.reviewer, decision); err == nil {
		t.Fatal("decision replay")
	}
	if _, err = s.ReviewRelease(h.reviewer, api.ReleaseReview{Change: api.ReleaseCommand{ReleaseRef: approved.ReleaseRef, Action: "execute"}, Proof: operatorProof()}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("substituted executor", err)
	}
	first := h.releaseTicket(t, h.actor, approved, "execute")
	second := h.releaseTicket(t, h.actor, approved, "execute")
	results := make(chan error, 3)
	for _, c := range []api.ReleaseApply{first, first, second} {
		go func() { _, err := s.ApplyRelease(h.actor, c); results <- err }()
	}
	wins := 0
	for range 3 {
		if <-results == nil {
			wins++
		}
	}
	if wins != 1 {
		t.Fatal("consumers", wins)
	}
	h.worker.Cycle(t.Context())
	h.worker.Cycle(t.Context())
	end, err := s.ReleaseDetail(h.reviewer, p.ReleaseRef)
	if err != nil || end.Executor != r.Applicant || end.State != "success" || len(end.Events) != 5 || len(end.Checks) < 2 || !end.Targets[0].Healthy || h.sends != 1 || h.switches != 1 {
		t.Fatal("timeline", err, end.State, end.Events, h.sends, h.switches)
	}
	if _, err = s.PreviewRelease(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("historical digest as new", err)
	}
}

func TestProductionReleaseInvalidation(t *testing.T) {
	for _, cause := range []string{"policy", "drift", "expired", "credential", "target", "revoke", "after_queue", "withdraw", "missing", "corrupt"} {
		t.Run(cause, func(t *testing.T) {
			h := newApproval(t)
			r := h.approvedRelease(t, h.reviewer, releaseInput(h.file.ID, "", h.target))
			ticket := h.releaseTicket(t, h.actor, r, "execute")
			switch cause {
			case "target":
				config := h.target.DeployConfig
				config.Service = "changed"
				proof, err := h.svc.ReviewTarget(h.actor, api.TargetReview{Config: config})
				if err != nil {
					t.Fatal(err)
				}
				if _, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: config, Token: proof.Token}); err != nil {
					t.Fatal(err)
				}
			case "credential":
				freeze := h.svc.Freeze
				h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, error) {
					v, err := freeze(ctx, tx, a, id)
					v.Reference.Version++
					return v, err
				}
			case "policy":
				h.svc.Hosts[0].Revision++
			case "drift":
				h.state.Slot = "outside"
			case "expired":
				h.now = h.now.Add(31 * time.Minute)
			case "revoke", "after_queue":
				if cause == "after_queue" {
					if _, err := h.svc.ApplyRelease(h.actor, ticket); err != nil {
						t.Fatal(err)
					}
				}
				if err := h.s.Withdraw(h.admin, withdraw(h.reviewRole)); err != nil {
					t.Fatal(err)
				}
			case "withdraw":
				h.transitionRelease(t, h.actor, r, "withdraw")
			case "missing", "corrupt":
				if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
					// Simulate storage loss outside the normal prune path, which
					// cannot delete the original while a hold exists.
					if cause == "missing" {
						if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_holds WHERE artifact_id=?", h.file.ID); err != nil {
							return err
						}
					}
					q := "DELETE FROM delivery_artifacts WHERE id=?"
					if cause == "corrupt" {
						q = "UPDATE delivery_artifacts SET content=x'00' WHERE id=?"
					}
					_, err := tx.ExecContext(ctx, q, h.file.ID)
					return err
				}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := h.svc.ApplyRelease(h.actor, ticket); err == nil {
				t.Fatal("stale release")
			}
			h.worker.Cycle(t.Context())
			if h.sends+h.switches != 0 {
				t.Fatal("effect after invalidation")
			}
			end, err := h.svc.ReleaseDetail(h.actor, r.ReleaseRef)
			if err != nil || cause == "after_queue" && (end.State != "paused" || end.Targets[0].Phase != "blocked") || cause == "expired" && end.State != "expired" {
				t.Fatal(end.State, err)
			}
		})
	}
}

func TestProductionReleaseRecoveryPauses(t *testing.T) {
	h := newApproval(t)
	r := h.approvedRelease(t, h.reviewer, releaseInput(h.file.ID, "", h.target))
	h.transitionRelease(t, h.actor, r, "execute")
	h.interrupt = "activate"
	j, err := h.bus.Claim(t.Context(), "process", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	handle := h.worker.Handlers[work.Route{Module: "delivery", Name: "release"}]
	if _, err := handle(t.Context(), j); !errors.Is(err, work.ErrLease) {
		t.Fatal(err)
	}
	w := work.NewWorker(h.bus)
	h.svc.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	w.Cycle(t.Context())
	end, err := h.svc.ReleaseDetail(h.actor, r.ReleaseRef)
	if err != nil || end.State != "paused" || end.Targets[0].Status != "review" || h.switches != 1 {
		t.Fatal(err, end.State, end.Events, h.switches)
	}
	ref := api.DeployRef{ProjectID: r.ProjectID, ID: end.Targets[0].ID}
	review, err := h.svc.ReviewReconcile(h.actor, api.DeployReview{Ref: ref})
	if err != nil {
		t.Fatal(err)
	}
	d, err := h.svc.Reconcile(h.actor, api.DeployApply{Ref: ref, Token: review.Token})
	if err != nil || d.Status != "success" || h.switches != 1 {
		t.Fatal(err, d.Status)
	}
}

func TestProductionReleaseRejectAndAlias(t *testing.T) {
	h := newApproval(t)
	if _, err := h.svc.PreviewRelease(h.actor, releaseInput(h.file.ID, "", h.target, h.target)); !errors.Is(err, access.ErrConflict) {
		t.Fatal("same service twice", err)
	}
	p := h.previewRelease(t, releaseInput(h.file.ID, "", h.target))
	r := h.transitionRelease(t, h.actor, p, "request")
	pending := h.releaseTicket(t, h.reviewer, r, "approve")
	rejected := h.transitionRelease(t, h.reviewer, r, "reject")
	if rejected.State != "rejected" || rejected.Comment == "" {
		t.Fatal("missing reason")
	}
	if _, err := h.svc.ApplyRelease(h.reviewer, pending); err == nil {
		t.Fatal("stale approval")
	}
	d, err := h.svc.ReleaseDetail(h.actor, r.ReleaseRef)
	if err != nil || len(d.Actions) > 0 || len(d.Events) != 2 || d.JobID != "" {
		t.Fatal("rejection", d.State, err)
	}
}

func TestProductionReleaseRequestAndDecisionClasses(t *testing.T) {
	h := newApproval(t)
	s := h.svc
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	applicant := deliveryFactor(t, h.roleLab, h.actor)
	reviewer := deliveryFactor(t, h.roleLab, h.reviewer)
	p := h.previewRelease(t, releaseInput(h.file.ID, "", h.target))
	cfg := h.target.DeployConfig
	cfg.Service = "replacement"
	effect, err := s.PreviewTarget(h.actor, cfg)
	if err != nil || effect.Releases != 1 || effect.Plans != 0 {
		t.Fatal("production impact", effect, err)
	}
	ack, err := s.ReviewTarget(h.actor, api.TargetReview{Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	request := h.releaseTicket(t, h.actor, p, "request")
	if _, err = s.ApplyRelease(h.reviewer, request); err == nil {
		t.Fatal("not applicant")
	}
	pending := oneInventoryWrite(t, func() (api.ProductionRelease, error) { return s.ApplyRelease(h.actor, request) })
	if _, err = s.ApplyTarget(h.actor, api.TargetApply{Config: cfg, Token: ack.Token}); err == nil {
		t.Fatal("pending request replaced preview")
	}
	if _, err = s.ReviewRelease(h.reviewer, api.ReleaseReview{Change: api.ReleaseCommand{ReleaseRef: pending.ReleaseRef, Action: "approve"}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("empty reason before verification", err)
	}
	reject := h.releaseTicket(t, h.reviewer, pending, "reject")
	if _, err = s.ApplyRelease(h.reviewer, api.ReleaseApply{Change: reject.Change}); err == nil {
		t.Fatal("silent rejection")
	}
	reject.Change.Action = "approve"
	if _, err = s.ApplyRelease(h.reviewer, reject); err == nil {
		t.Fatal("rejection ticket granted approval")
	}
	verified := func(actor context.Context, c api.ReleaseCommand, code string) api.ReleaseApply {
		t.Helper()
		r := api.ReleaseReview{Change: c, Proof: operatorProof()}
		if _, err := s.ReviewRelease(actor, r); !errors.Is(err, access.ErrDenied) {
			t.Fatal("missing factor", c.Action, err)
		}
		r.Proof.Code = code
		ticket, err := s.ReviewRelease(actor, r)
		if err != nil {
			t.Fatal(c.Action, err)
		}
		return api.ReleaseApply{Change: c, Token: ticket.Token}
	}
	h.now = h.now.Add(30 * time.Second)
	approved, err := s.ApplyRelease(h.reviewer, verified(h.reviewer, reject.Change, reviewer()))
	if err != nil {
		t.Fatal(err)
	}
	withdraw := h.releaseTicket(t, h.actor, approved, "withdraw")
	if _, err = s.ApplyRelease(h.actor, api.ReleaseApply{Change: withdraw.Change}); err == nil {
		t.Fatal("silent withdrawal")
	}
	execute := withdraw
	execute.Change.Action = "execute"
	if _, err = s.ApplyRelease(h.actor, execute); err == nil {
		t.Fatal("withdrawal ticket used to execute")
	}
	old := verified(h.actor, execute.Change, applicant())
	if _, err = s.ApplyRelease(h.actor, withdraw); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyRelease(h.actor, old); err == nil {
		t.Fatal("withdrawn release still executable")
	}
	h.worker.Cycle(t.Context())
	if h.sends+h.switches != 0 {
		t.Fatal("request or withdrawal triggered deployment")
	}
}

func TestProductionReleaseRollbackRequiresNewApproval(t *testing.T) {
	h := newApproval(t)
	s := h.svc
	deploy := func(in api.ReleaseInput) api.ProductionRelease {
		t.Helper()
		approved := h.approvedRelease(t, h.reviewer, in)
		h.transitionRelease(t, h.actor, approved, "execute")
		h.worker.Cycle(t.Context())
		h.worker.Cycle(t.Context())
		v, err := s.ReleaseDetail(h.actor, approved.ReleaseRef)
		if err != nil || v.State != "success" {
			t.Fatal(v.State, err)
		}
		return v.ProductionRelease
	}
	first := deploy(releaseInput(h.file.ID, "", h.target))
	initial := h.state.Digest
	second := h.seedArtifactData(t, h.space, 0, []byte("next"))
	newer := deploy(releaseInput(second.ID, "", h.target))
	if initial == h.state.Digest {
		t.Fatal("replacement not installed")
	}
	if _, err := s.PreviewRelease(h.actor, releaseInput(h.file.ID, newer.ID, h.target)); err == nil {
		t.Fatal("wrong historical release")
	}
	input := releaseInput(h.file.ID, first.ID, h.target)
	_, onlyRelease, _ := h.operator(t, "releaser", "delivery.read", "delivery.artifacts", "delivery.request", "delivery.execute", "projects.read", "projects.automate", "nodes.read", "ssh.read", "ssh.use", "vault.use")
	if _, err := s.PreviewRelease(onlyRelease, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing rollback permission", err)
	}
	restore := h.previewRelease(t, input)
	queued := h.transitionRelease(t, h.actor, restore, "request")
	execute := api.ReleaseCommand{ReleaseRef: queued.ReleaseRef, Action: "execute"}
	if _, err := s.ReviewRelease(h.actor, api.ReleaseReview{Change: execute, Proof: operatorProof()}); err == nil {
		t.Fatal("missing rollback approval")
	}
	approved := h.transitionRelease(t, h.reviewer, queued, "approve")
	execute.ReleaseRef = approved.ReleaseRef
	if _, err := s.ApplyRelease(h.actor, api.ReleaseApply{Change: execute}); err == nil {
		t.Fatal("rollback without proof")
	}
	h.transitionRelease(t, h.actor, approved, "execute")
	h.worker.Cycle(t.Context())
	h.worker.Cycle(t.Context())
	if h.state.Digest != initial || h.sends != 3 || h.switches != 3 {
		t.Fatal("expected one restoration of the original", h.sends, h.switches)
	}
}
