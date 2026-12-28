package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryDefinitionCreationAndRevision(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure", "delivery.build")
	s := h.svc
	s.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	const key = "21e01c79-5a55-412c-ae45-a1b010ccfc61"
	create := api.BuildApply{RequestID: key, Profile: api.BuildProfile{ProjectID: h.set.ProjectID, Machine: h.target.Machine, Name: "验证应用", Script: "printf first", Timeout: 60}}
	p := oneInventoryWrite(t, func() (api.BuildProfile, error) { return s.ApplyBuild(h.actor, create) })
	cfg := h.target.DeployConfig
	cfg.ID, cfg.Revision, cfg.Service = "", 0, "other"
	target := api.TargetApply{Config: cfg, RequestID: key}
	dst := oneInventoryWrite(t, func() (api.DeployTarget, error) { return s.ApplyTarget(h.actor, target) })
	if p.Revision != 1 || dst.Revision != 1 || p.ID == dst.ID || h.sends+h.switches != 0 {
		t.Fatal("create", p.Revision, dst.Revision)
	}
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE subject=? AND outcome='ok' AND action IN ('impact.issue','confirmation.issue')", h.user.ID).Scan(&n); err != nil || n != 0 {
		t.Fatal("ticket on ordinary save", n, err)
	}
	if err := h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE subject=? AND outcome='ok' AND action IN ('delivery.configure','delivery.targets','delivery.sources')", h.user.ID).Scan(&n); err != nil || n != 4 {
		t.Fatal("audit", n, err)
	}
	p.Script = "printf second"
	info, err := s.PreviewBuild(h.actor, p)
	if err != nil || info.User != "ci" || info.Fingerprint != dst.Fingerprint {
		t.Fatal("host", info, err)
	}
	if _, err = s.ApplyBuild(h.actor, api.BuildApply{Profile: p}); err == nil {
		t.Fatal("silent replacement")
	}
	issue := func() api.BuildApply {
		t.Helper()
		ticket, err := s.ReviewBuild(h.actor, api.BuildReview{Profile: p})
		if err != nil {
			t.Fatal(err)
		}
		return api.BuildApply{Profile: p, Token: ticket.Token}
	}
	stopped := issue()
	if err = h.s.CancelConfirmation(h.actor, api.CancelTicket{Token: stopped.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyBuild(h.actor, stopped); err == nil {
		t.Fatal("cancelled revision")
	}
	expired := issue()
	h.now = h.now.Add(3 * time.Minute)
	if _, err = s.ApplyBuild(h.actor, expired); err == nil {
		t.Fatal("expired revision")
	}
	save := issue()
	other := mustLogin(t, h.s, "east", "integrator", operatorProof().Password)
	if _, err = s.ApplyBuild(other, save); err == nil {
		t.Fatal("another session")
	}
	altered := save
	altered.Profile.Script = "printf third"
	if _, err = s.ApplyBuild(h.actor, altered); err == nil {
		t.Fatal("changed command")
	}
	if _, err = s.ApplyTarget(h.actor, api.TargetApply{Config: dst.DeployConfig, Token: save.Token}); err == nil {
		t.Fatal("substituted action")
	}
	if v, err := s.ApplyBuild(h.actor, save); err != nil || v.Revision != 2 || v.Script != p.Script {
		t.Fatal("new revision", err)
	}
	if _, err = s.ApplyBuild(h.actor, save); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	if _, err = s.ApplyBuild(h.actor, create); !errors.Is(err, access.ErrConflict) {
		t.Fatal("retried create", err)
	}
	if err = h.s.Logout(other); err != nil {
		t.Fatal(err)
	}
	create.RequestID = ""
	if _, err = s.ApplyBuild(other, create); err == nil {
		t.Fatal("logged out")
	}
	if err = h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyBuild(h.actor, create); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
}

func TestDeliveryAuditFailureAndLegacyClient(t *testing.T) {
	h := newDelivery(t)
	s := h.svc
	value := h.set
	value.Items = append(value.Items, api.RepoSpec{Alias: "lib", Origin: "local", Directory: "lib", Kind: "branch", Ref: "main"})
	// A legacy client may request a ticket even for a pure addition. Never
	// ignore an invalid ticket in the direct-save branch.
	if _, err := s.Apply(h.actor, api.RepoApply{Set: value, Token: "invalid"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ignored ticket", err)
	}
	ticket, err := s.Review(h.actor, api.RepoReview{Set: value, Proof: operatorProof()})
	if err != nil {
		t.Fatal(err)
	}
	legacy := api.RepoApply{Set: value, Token: ticket.Token}
	sqlWrite := func(query string) {
		t.Helper()
		if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, query)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	sqlWrite(`CREATE TRIGGER reject_sources BEFORE INSERT ON audit_records
 WHEN NEW.action='delivery.sources' AND NEW.outcome='ok' BEGIN SELECT RAISE(ABORT,'injected'); END;`)
	for _, request := range []api.RepoApply{{Set: value}, legacy} {
		if _, err = s.Apply(h.actor, request); err == nil {
			t.Fatal("unaudited change")
		}
	}
	page, err := s.Repositories(h.actor, api.ProjectRef{ID: h.set.ProjectID})
	if err != nil || page.Set.Revision != 1 || len(page.Set.Items) != 1 {
		t.Fatal("partial write", err)
	}
	sqlWrite("DROP TRIGGER reject_sources")
	if out, err := s.Apply(h.actor, legacy); err != nil || out.Revision != 2 {
		t.Fatal("ticket not rolled back", err)
	}
	var consumed int
	if err = h.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE subject=? AND action='impact.consume' AND outcome='ok'", h.user.ID).Scan(&consumed); err != nil || consumed != 1 {
		t.Fatal("audit", consumed, err)
	}
}

func TestDeliverySourceAdditionsAndDependencyDrift(t *testing.T) {
	h := newDelivery(t)
	s := h.svc
	extra := api.RepoSpec{Alias: "second", Origin: "local", Directory: "second", Kind: "branch", Ref: "main"}
	before := h.set
	before.Items = []api.RepoSpec{extra, h.set.Items[0]}
	impact, err := s.PreviewSources(h.actor, before)
	if err != nil || impact.RequiresConfirmation {
		t.Fatal("addition only", impact, err)
	}
	source := s.Origins["local"]
	changed := source
	changed.Repository = "other/application"
	s.Origins["local"] = changed
	impact, err = s.PreviewSources(h.actor, before)
	if err != nil || !impact.OriginsChanged || !impact.RequiresConfirmation {
		t.Fatal("replaced origin", impact, err)
	}
	if _, err = s.Apply(h.actor, api.RepoApply{Set: before}); err == nil {
		t.Fatal("silently accepted new registry")
	}
	s.Origins["local"] = source
	v := oneInventoryWrite(t, func() (api.RepoSet, error) { return s.Apply(h.actor, api.RepoApply{Set: before}) })
	ref := api.RepoRef{ProjectID: v.ProjectID, Revision: v.Revision}
	if _, err = s.Lock(h.actor, ref); err != nil {
		t.Fatal(err)
	}
	extra.Alias, extra.Directory = "third", "third"
	v.Items = append(v.Items, extra)
	impact, err = s.PreviewSources(h.actor, v)
	if err != nil || !impact.RequiresConfirmation || impact.Locks != 1 || len(impact.RecentLocks) != 1 {
		t.Fatal("affected locks", impact, err)
	}
	if _, err = s.Apply(h.actor, api.RepoApply{Set: v}); err == nil {
		t.Fatal("invalidated pinned checkout")
	}
	ack, err := s.Review(h.actor, api.RepoReview{Set: v})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Lock(h.actor, ref); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Apply(h.actor, api.RepoApply{Set: v, Token: ack.Token}); err == nil {
		t.Fatal("new lock not covered by confirmation")
	}
	v = h.configure(t, v)
	v.Items = v.Items[1:]
	if _, err = s.Apply(h.actor, api.RepoApply{Set: v}); err == nil {
		t.Fatal("removed a source without confirmation")
	}
	if err = h.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, h.s, "east", "root", testSecret)
	west, err := h.s.CreateSpace(root, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := h.s.Switch(root, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	foreign := h.set
	foreign.Revision = 0
	if _, err = s.Apply(app.WithSession(t.Context(), session), api.RepoApply{Set: foreign}); err == nil {
		t.Fatal("foreign project")
	}
}

func TestDeliveryTargetConfirmationIncludesTestPlans(t *testing.T) {
	h := newTransfers(t, "test")
	s := h.svc
	plan, err := s.PreviewDeploy(h.actor, h.input())
	if err != nil || plan.RunAs != "ci" {
		t.Fatal("preview", err)
	}
	ref := api.DeployRef{ProjectID: h.set.ProjectID, ID: plan.ID}
	if _, err = s.ApplyDeploy(h.actor, api.DeployApply{Ref: ref}); err == nil {
		t.Fatal("unconfirmed deployment")
	}
	cfg := h.target.DeployConfig
	wrongService := cfg
	wrongService.Service = "changed"
	if _, err := s.PreviewTarget(h.actor, wrongService); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("target may not be reassigned to a different service: %v", err)
	}
	cfg.Name = "另一台服务器"
	cfg.Machine.Target = "otherServer"
	cfg.Machine.Reference = "otherReference"
	effects, err := s.PreviewTarget(h.actor, cfg)
	if err != nil || effects.Plans != 1 || effects.Target.Machine != cfg.Machine || effects.Target.Path != "/srv/releases/app" || effects.User != "ci" {
		t.Fatal("target impact", effects, err)
	}
	if _, err = s.ApplyTarget(h.actor, api.TargetApply{Config: cfg}); err == nil {
		t.Fatal("silent redirect")
	}
	c, err := s.ReviewTarget(h.actor, api.TargetReview{Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyDeploy(h.actor, api.DeployApply{Ref: ref, Token: c.Token}); err == nil {
		t.Fatal("target ticket used to deploy")
	}
	s.Hosts[0].Revision++
	if _, err = s.ApplyTarget(h.actor, api.TargetApply{Config: cfg, Token: c.Token}); err == nil {
		t.Fatal("host policy changed after review")
	}
	c, err = s.ReviewTarget(h.actor, api.TargetReview{Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := s.ApplyTarget(h.actor, api.TargetApply{Config: cfg, Token: c.Token}); err != nil || v.Revision != 2 || v.PolicyRevision != s.Hosts[0].Revision {
		t.Fatal("target revision", err)
	}
	if _, err = s.ReviewDeploy(h.actor, api.DeployReview{Ref: ref}); err == nil || h.sends+h.switches != 0 {
		t.Fatal("stale plan")
	}
}

func deliveryFactor(t *testing.T, h *roleLab, actor context.Context) func() string {
	t.Helper()
	factor, err := h.s.BeginAuthenticator(actor, operatorProof())
	if err != nil {
		t.Fatal(err)
	}
	code := func() string {
		t.Helper()
		v, e := totp.GenerateCode(factor.Secret, h.now)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	if err = h.s.EnableAuthenticator(actor, api.ActivateAuthenticator{Code: code()}); err != nil {
		t.Fatal(err)
	}
	return code
}

func TestDeliveryTriggerDraftAndAutomationAuthority(t *testing.T) {
	h := hooksFixture(t)
	s := h.svc
	src := h.set
	src.Items = append(src.Items, api.RepoSpec{Alias: "second", Origin: "local", Directory: "second", Kind: "branch", Ref: "main"})
	effect, err := s.PreviewSources(h.actor, src)
	if err != nil || !effect.RequiresConfirmation || len(effect.Bindings) != 1 || effect.Bindings[0].ID != h.push.ID {
		t.Fatal("hook not pinned", effect, err)
	}
	if err = h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	code := deliveryFactor(t, h.roleLab, h.actor)
	input := api.RepoTrigger{ProjectID: h.set.ProjectID, Alias: "app", Method: "poll", Seconds: 30}
	draft := oneInventoryWrite(t, func() (api.RepoTrigger, error) { return s.HookApply(h.actor, api.RepoHookApply{Trigger: input}) })
	if _, err = s.Poll(h.actor, api.RepoHookRef{ID: draft.ID, Revision: draft.Revision}); err == nil {
		t.Fatal("polled a draft")
	}
	var next int64
	if err = h.db.Read().QueryRow("SELECT next_at FROM delivery_hooks WHERE id=?", draft.ID).Scan(&next); err != nil || next != 0 {
		t.Fatal("scheduled a draft", next, err)
	}
	draft.Rule = h.push.Rule
	current, err := s.HookApply(h.actor, api.RepoHookApply{Trigger: draft})
	if err != nil || current.Enabled || current.Revision != 2 {
		t.Fatal("edit disabled", err)
	}
	current.Enabled = true
	if _, err = s.HookApply(h.actor, api.RepoHookApply{Trigger: current}); err == nil {
		t.Fatal("unverified activation")
	}
	review := api.RepoHookReview{Trigger: current, Proof: operatorProof()}
	if _, err = s.HookReview(h.actor, review); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing second factor", err)
	}
	review.Proof.Code = code()
	if _, err = s.HookReview(h.actor, review); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reused enrollment code", err)
	}
	h.now = h.now.Add(30 * time.Second)
	review.Proof.Code = code()
	review.Trigger.Seconds = 5
	if _, err = s.HookReview(h.actor, review); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("validation before factor", err)
	}
	review.Trigger = current
	proof, err := s.HookReview(h.actor, review)
	if err != nil {
		t.Fatal("valid activation", err)
	}
	altered := current
	altered.Seconds++
	if _, err = s.HookApply(h.actor, api.RepoHookApply{Trigger: altered, Token: proof.Token}); err == nil {
		t.Fatal("changed interval")
	}
	live, err := s.HookApply(h.actor, api.RepoHookApply{Trigger: current, Token: proof.Token})
	if err != nil || !live.Enabled {
		t.Fatal("activate", err)
	}
	if _, err = s.Poll(h.actor, api.RepoHookRef{ID: live.ID, Revision: live.Revision}); err == nil {
		t.Fatal("unconfirmed poll")
	}
	poll, err := s.HookReview(h.actor, api.RepoHookReview{Action: "poll", Trigger: live})
	if err != nil {
		t.Fatal(err)
	}
	stopped := live
	stopped.Enabled = false
	if _, err = s.HookApply(h.actor, api.RepoHookApply{Trigger: stopped, Token: poll.Token}); err == nil {
		t.Fatal("poll used to stop")
	}
	altered = stopped
	altered.Seconds++
	if _, err = s.HookReview(h.actor, api.RepoHookReview{Trigger: altered}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("edit while stopping", err)
	}
	stop, err := s.HookReview(h.actor, api.RepoHookReview{Trigger: stopped})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.HookApply(h.actor, api.RepoHookApply{Trigger: stopped}); err == nil {
		t.Fatal("stopped silently")
	}
	halted, err := s.HookApply(h.actor, api.RepoHookApply{Trigger: stopped, Token: stop.Token})
	if err != nil || halted.Enabled {
		t.Fatal(err)
	}
	if _, err = s.Poll(h.actor, api.RepoHookRef{ID: live.ID, Revision: live.Revision, Token: poll.Token}); err == nil {
		t.Fatal("stale poll")
	}
	halted.Enabled = true
	if _, err = s.HookApply(h.actor, api.RepoHookApply{Trigger: halted, Token: stop.Token}); err == nil || h.effect.calls.Load() != 0 {
		t.Fatal("impact ticket activated automation")
	}
}
