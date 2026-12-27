package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	opsmodule "github.com/Yui100901/matrestra/internal/modules/ops"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	ssh "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
)

func retirementLab(t *testing.T) *opsLab {
	t.Helper()
	r, member := retirementHosts(t, opsmodule.Bundle)
	r.bind(t, member, r.create(t, "retire", "ops.read", "ops.retire"), domain.Whole)
	return r
}

// A real SSH trust lookup reads the synthetic node bindings. There is no
// vault or connection adapter on this lookup, even for rotated credentials.
func retirementHosts(t *testing.T, installed module.Bundle) (*opsLab, api.Member) {
	t.Helper()
	r := operationsWithManifest(t, installed)
	acct, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	r.bind(t, acct.Member, r.create(t, "host-access", "nodes.read", "vault.use"), domain.Whole)
	resolve := r.svc.Resolve
	r.svc.Resolve = func(ctx context.Context, tx *sql.Tx, space, id string) (api.NodeDetail, error) {
		node, err := resolve(ctx, tx, space, id)
		node.Endpoints = []api.NodeEndpoint{{ID: "endpoint-" + id, Transport: "ssh", Host: "127.0.0.1", Port: 22}}
		return node, err
	}
	freeze := r.svc.Freeze
	r.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		b := &v.Binding
		b.Address, b.State, b.Observed = "127.0.0.1:22", "trusted", b.Trusted
		b.EndpointID, b.CredentialID, b.Revision = "endpoint-"+id, "key-"+id, b.Version
		return v, err
	}
	remote := &ssh.Service{Runtime: r.runtime(), Resolve: r.svc.Resolve}
	r.svc.Trusted = remote.TrustedBinding
	return r, acct.Member
}

func (r *opsLab) storeTrust(t *testing.T, ids ...string) {
	t.Helper()
	err := r.s.Run(r.actor, "ops.test", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		for _, id := range ids {
			v, err := r.svc.Freeze(ctx, tx, a, id)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(v.Binding)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO ssh_bindings(space_id,node_id,revision,binding) VALUES(?,?,?,?)
 ON CONFLICT(space_id,node_id) DO UPDATE SET revision=excluded.revision,binding=excluded.binding`, a.Space, id, v.Binding.Revision, raw); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (r *opsLab) advanceSchedule(t *testing.T) api.OpsPage {
	t.Helper()
	r.now = r.now.Add(time.Minute)
	for range 5 {
		r.worker.Cycle(t.Context())
	}
	page, err := r.svc.List(r.actor)
	if err != nil || len(page.Ticks) == 0 {
		t.Fatal("missing tick", err)
	}
	return page
}

func (r *opsLab) pauseSchedule(t *testing.T) api.OpsChange {
	t.Helper()
	r.now = r.now.Truncate(time.Minute).Add(time.Minute)
	d := sampleOps()
	d.Cron, d.Zone, d.Missed = "* * * * *", "UTC", "once"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	r.worker.Cycle(t.Context())
	r.fail = "a"
	page := r.advanceSchedule(t)
	if len(page.Runs) != 1 || page.Runs[0].Status != "paused" || len(r.calls) != 1 {
		t.Fatal(page.Runs, r.calls)
	}
	r.fail = ""
	return api.OpsChange{Action: "retire", Run: page.Runs[0].OpsRef, Evidence: "case-426"}
}

func (r *opsLab) fillRecentHistory(t *testing.T) {
	t.Helper()
	r.now = r.now.Add(time.Second)
	d := api.OpsDefinition{Name: "其他读取", Kind: "read", Path: "app.conf", Nodes: []string{"another"}, Batches: []int{1}, Threshold: 1}
	for range 100 {
		p := r.preview(t, api.OpsChange{Action: "run", Definition: d})
		if _, err := r.svc.Apply(r.actor, api.OpsApply{ID: p.ID}); err != nil {
			t.Fatal(err)
		}
		r.worker.Cycle(t.Context())
	}
}

func TestOpsRetireEarlierPauses(t *testing.T) {
	r := retirementLab(t)
	first := r.pauseSchedule(t)
	r.now = r.now.Add(time.Second)
	r.fail = "a"
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: r.plan(t)}).RunID
	second := r.cycle(t, id)
	r.replaceSchedule(t, true)
	r.fillRecentHistory(t)
	for _, ref := range []api.OpsRef{first.Run, second.Summary.OpsRef} {
		page, err := r.svc.List(r.actor)
		if err != nil || len(page.Runs) != 100 || len(page.Plans) != 1 || page.Plans[0].EarlierPause == nil || *page.Plans[0].EarlierPause != ref {
			t.Fatal("older pause not reachable", err)
		}
		applyOps(t, r.svc, r.actor, api.OpsChange{Action: "retire", Run: ref, Evidence: first.Evidence})
		if ref == first.Run {
			if next := r.advanceSchedule(t); next.Ticks[0].Status != "overlap" {
				t.Fatal("released another pause", next.Ticks)
			}
		}
	}
	if page, err := r.svc.List(r.actor); err != nil || page.Plans[0].EarlierPause != nil || len(r.calls) != 102 {
		t.Fatal("closed run still offered", err, len(r.calls))
	}
}

func (r *opsLab) replaceSchedule(t *testing.T, rotate bool) {
	t.Helper()
	if rotate {
		r.version++
	}
	d := r.plan(t)
	d.Name = "换版定时方案"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	r.storeTrust(t, d.Nodes...)
}

func TestOpsRetireExpiredPause(t *testing.T) {
	r := retirementLab(t)
	ch := r.pauseSchedule(t)
	resume := r.impact(t, r.preview(t, api.OpsChange{Action: "resume", Run: ch.Run}))
	if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
		t.Fatal("retired a valid pause", err)
	}
	r.replaceSchedule(t, true)
	freeze, invoke := r.svc.Freeze, r.svc.Invoke
	r.svc.Freeze = func(context.Context, *sql.Tx, access.Subject, string) (contract.Target, error) {
		t.Error("resolved a credential")
		return contract.Target{}, access.ErrDenied
	}
	r.svc.Invoke = func(context.Context, ops.Call, ops.Guard) (api.OpsResult, error) {
		t.Error("connected to a host")
		return api.OpsResult{}, access.ErrDenied
	}
	p := r.preview(t, ch)
	if p.Replacement == nil || p.Replacement.Definition.Revision != 2 || p.Definition.Revision != 1 ||
		p.Replacement.Definition.Name != "换版定时方案" || p.Evidence != ch.Evidence || p.Run == nil || *p.Run != ch.Run || len(p.Targets) != 4 {
		t.Fatal("incorrect impact")
	}
	for i, v := range p.Targets {
		if v.Node != sampleOps().Nodes[i+1] || v.SSHUser != "" || v.CredentialVersion != 1 {
			t.Fatal("changed original target", i)
		}
	}
	before, err := r.svc.Detail(r.actor, ch.Run)
	if err != nil || before.Summary.Status != "paused" || before.Summary.Pending != 4 || !before.Results[0].Retryable {
		t.Fatal("preview mutated the pause", err)
	}
	if _, err := r.svc.Apply(r.actor, api.OpsApply{ID: p.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("retired without confirmation", err)
	}
	in := r.impact(t, p)
	if _, err = r.svc.Apply(r.actor, api.OpsApply{ID: p.ID, Token: resume.Token}); err == nil {
		t.Fatal("accepted a resume token")
	}
	other := ch
	other.Evidence = "changed"
	if _, err = r.svc.Apply(r.actor, api.OpsApply{ID: r.preview(t, other).ID, Token: in.Token}); err == nil {
		t.Fatal("changed evidence")
	}
	// The scheduler has not handled the due point yet. It must see the
	// pause first. Nor can a ticket spanning that tick release the next one.
	at := r.now
	r.now = time.UnixMilli(p.Replacement.NextAt)
	if _, err = r.svc.Apply(r.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("released due schedule", err)
	}
	r.now = at
	page := r.advanceSchedule(t)
	if page.Ticks[0].Status != "overlap" || page.Ticks[0].RunID != "" || len(page.Runs) != 1 {
		t.Fatal(page.Ticks)
	}
	if _, err = r.svc.Apply(r.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted changed next time", err)
	}
	got := applyOps(t, r.svc, r.actor, ch)
	after := r.cycle(t, ch.Run.ID)
	if got.RunID != ch.Run.ID || got.PlanID != "" || after.Summary.Status != "blocked" || after.Summary.Failed != 1 ||
		after.Summary.Pending != 0 || after.Summary.Stopped != 4 || after.Summary.Revision != ch.Run.Revision+1 ||
		len(after.History) != 5 || after.History[4] != before.History[0] || after.Results[0].Retryable ||
		!reflect.DeepEqual(before.Targets, after.Targets) || !reflect.DeepEqual(before.Definition, after.Definition) {
		t.Fatal("lost history or wrong terminal state", after.Summary)
	}
	for i, v := range after.Results[1:] {
		old := before.Results[i+1]
		old.Status, old.Evidence = "blocked", ch.Evidence
		if v != old || after.History[3-i] != v {
			t.Fatal("rewritten pending item", v)
		}
	}
	for _, action := range []string{"retire", "resume", "retry"} {
		q := api.OpsChange{Action: action, Run: after.Summary.OpsRef}
		if action == "retire" {
			q.Evidence = ch.Evidence
		}
		if _, err = r.svc.Preview(r.actor, q); !errors.Is(err, access.ErrConflict) {
			t.Fatal("reopened closed run", action, err)
		}
	}
	latest, err := r.svc.List(r.actor)
	if err != nil || !reflect.DeepEqual(page.Plans, latest.Plans) || !reflect.DeepEqual(page.Ticks, latest.Ticks) || len(r.calls) != 1 {
		t.Fatal("retirement changed schedule or dispatched", err)
	}
	for action, want := range map[string]int{"ops.retire": 1, "ops.dispatch": 1, "ops.resume": 0, "ops.scheduled": 1} {
		var count int
		if err := r.db.Read().QueryRow("SELECT count(*) FROM audit_records WHERE action=? AND subject=? AND outcome='ok'", action, after.Summary.Member).Scan(&count); err != nil || count != want {
			t.Fatal(action, count, err)
		}
	}
	r.svc.Freeze, r.svc.Invoke = freeze, invoke
	page = r.advanceSchedule(t)
	if len(page.Runs) != 2 || page.Ticks[0].Status != "scheduled" || page.Ticks[0].RunID == ch.Run.ID ||
		page.Runs[0].Status != "success" || page.Runs[0].Name != "换版定时方案" || len(r.calls) != 6 {
		t.Fatal("replacement did not run", page.Ticks, page.Runs, r.calls)
	}
	slices.Sort(r.calls[1:])
	if !slices.Equal(r.calls[1:], sampleOps().Nodes) {
		t.Fatal(r.calls)
	}
	r.version++
	if page := r.advanceSchedule(t); page.Ticks[0].Status != "blocked" || len(r.calls) != 6 {
		t.Fatal("replacement bypassed live checks", page.Ticks)
	}
}

func TestOpsRetireAuthority(t *testing.T) {
	r := retirementLab(t)
	ch := r.pauseSchedule(t)
	r.replaceSchedule(t, false)
	for _, q := range []api.OpsChange{
		{Action: "retire", Run: ch.Run}, {Action: "retire", Run: ch.Run, Evidence: "not valid"},
		{Action: "retire", Run: ch.Run, Evidence: ch.Evidence, Node: "a"},
		{Action: "retire", Run: ch.Run, Evidence: ch.Evidence, Outcome: "success"},
		{Action: "retire", Run: ch.Run, Evidence: ch.Evidence, Definition: r.plan(t)},
	} {
		if _, err := r.svc.Preview(r.actor, q); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("accepted invalid disposition", err)
		}
	}
	in := r.impact(t, r.preview(t, ch))
	deny := func(ctx context.Context) {
		t.Helper()
		if _, err := r.svc.Apply(ctx, in); err == nil {
			t.Fatal("stale or unauthorized disposition")
		}
	}
	deny(mustLogin(t, r.s, "east", "operator", operatorProof().Password))
	if err := r.s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, r.s, "east", "root", testSecret)
	deny(root)
	if _, err := r.svc.Preview(root, ch); !errors.Is(err, access.ErrDenied) {
		t.Fatal("root disposed another member's run", err)
	}
	_, otherCtx, _ := r.operator(t, "other", "ops.read", "ops.command", "ops.reconcile", "ops.retire", "ops.schedule", "nodes.read", "ssh.read", "ssh.use", "vault.use")
	deny(otherCtx)
	if _, err := r.svc.Preview(otherCtx, ch); !errors.Is(err, access.ErrDenied) {
		t.Fatal("disposed another member's run", err)
	}
	d := r.plan(t)
	d.Nodes, d.Batches = []string{"z"}, []int{1}
	d.Kind, d.Command, d.Path = "read", "", "app.conf"
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: d})
	r.storeTrust(t, "z")
	deny(r.actor)
	in = r.impact(t, r.preview(t, ch))
	acct, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	deny(r.actor)
	r.bind(t, acct.Member, r.create(t, "runner", "ops.read", "ops.command", "ssh.read", "ssh.use"), domain.Whole)
	role := r.create(t, "scheduler", "ops.read", "ops.schedule")
	whole := r.bind(t, acct.Member, role, domain.Whole)
	if _, err = r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing current file read permission", err)
	}
	r.bind(t, acct.Member, r.create(t, "reader", "ops.read", "ops.file_read"), domain.Whole)
	if err = r.s.Withdraw(r.admin, withdraw(whole)); err != nil {
		t.Fatal(err)
	}
	for _, ids := range [][]string{{"z"}, sampleOps().Nodes} {
		g := grant(acct.Member, role, domain.Whole)
		g.Scopes = nil
		for _, id := range ids {
			g.Scopes = append(g.Scopes, nodes.Scope(api.Node{ID: id, Kind: "server"}))
		}
		b, err := r.s.Grant(r.admin, g)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrDenied) {
			t.Fatal("partial scope", ids, err)
		}
		if err = r.s.Withdraw(r.admin, withdraw(b)); err != nil {
			t.Fatal(err)
		}
	}
	b := r.bind(t, acct.Member, role, domain.Whole)
	deny(r.actor)
	in = r.impact(t, r.preview(t, ch))
	if err = r.s.Withdraw(r.admin, withdraw(b)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, acct.Member, role, domain.Whole)
	deny(r.actor)
	in = r.impact(t, r.preview(t, ch))
	west, err := r.s.CreateSpace(r.admin, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := r.s.Switch(r.admin, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	foreign := iam.WithSession(t.Context(), session)
	deny(foreign)
	if _, err := r.svc.Preview(foreign, ch); !errors.Is(err, access.ErrDenied) {
		t.Fatal("foreign run visible", err)
	}
	r.now = r.now.Add(2 * time.Minute)
	deny(r.actor)
	if v, err := r.svc.Detail(r.actor, ch.Run); err != nil || v.Summary.OpsRef != ch.Run || len(r.calls) != 1 {
		t.Fatal("run changed", v.Summary, err)
	}
}

func TestOpsRetireRaces(t *testing.T) {
	r := retirementLab(t)
	ch := r.pauseSchedule(t)
	resume := r.impact(t, r.preview(t, api.OpsChange{Action: "resume", Run: ch.Run}))
	r.replaceSchedule(t, false)
	// A rename invalidates the old job even though the old credential is
	// still usable. Neither a racing resume nor a duplicate close may win.
	for _, action := range []string{"resume", "retry"} {
		if _, err := r.svc.Preview(r.actor, api.OpsChange{Action: action, Run: ch.Run}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("obsolete recovery allowed", action, err)
		}
	}
	one := r.impact(t, r.preview(t, ch))
	another := r.impact(t, r.preview(t, ch))
	start := make(chan struct{})
	results := make(chan api.OpsApply, 4)
	for _, in := range []api.OpsApply{one, another, one, resume} {
		go func() {
			<-start
			if _, err := r.svc.Apply(r.actor, in); err != nil {
				in = api.OpsApply{}
			}
			results <- in
		}()
	}
	close(start)
	committed := 0
	for range 4 {
		if got := <-results; got.ID != "" {
			if got == resume {
				t.Error("resumed an obsolete plan")
			}
			committed++
		}
	}
	v := r.cycle(t, ch.Run.ID)
	if committed != 1 || v.Summary.Stopped != 4 || len(v.History) != 5 || len(r.calls) != 1 {
		t.Fatal("duplicate finish or dispatch", committed, v.Summary, len(v.History), r.calls)
	}
}

func TestOpsRetireRejectsUnverifiedTargetsAndJobs(t *testing.T) {
	r := retirementLab(t)
	ch := r.pauseSchedule(t)
	r.replaceSchedule(t, true)
	in := r.impact(t, r.preview(t, ch))
	trusted := r.svc.Trusted
	for _, change := range []func(*api.SSHBinding){
		func(b *api.SSHBinding) { b.NodeRevision++ },
		func(b *api.SSHBinding) { b.State = "unverified" },
		func(b *api.SSHBinding) { b.Observed.Fingerprint = "different" },
		func(b *api.SSHBinding) { b.Trusted.Fingerprint = "replaced"; b.Observed = b.Trusted },
		func(b *api.SSHBinding) { b.User = "other" },
		func(b *api.SSHBinding) { b.Address = "127.0.0.1:2222" },
	} {
		r.svc.Trusted = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.SSHBinding, error) {
			b, err := trusted(ctx, tx, a, id)
			if id == "e" {
				change(&b)
			}
			return b, err
		}
		if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
			t.Fatal("untrusted target", err)
		}
	}
	r.svc.Trusted = trusted
	r.protectProduction("host-a")
	if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ignored a new host protection", err)
	}
	r.protectProduction("none")
	r.version++
	r.storeTrust(t, "a")
	if _, err := r.svc.Apply(r.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted a binding change after review", err)
	}
	if err := r.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE jobs SET state='leased' WHERE target=? AND module='ops' AND kind='batch'", ch.Run.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				t.Error("missing coordinator", n)
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted an active job", err)
	}
}

func TestOpsRetireKeepsUnknownReceipts(t *testing.T) {
	r := retirementLab(t)
	applyOps(t, r.svc, r.actor, api.OpsChange{Action: "save", Definition: sampleOps()})
	d := r.plan(t)
	id := applyOps(t, r.svc, r.actor, api.OpsChange{Action: "run", Definition: d}).RunID
	active, err := r.svc.Detail(r.actor, api.OpsRef{ID: id})
	if err != nil || active.Summary.Status != "running" {
		t.Fatal("missing active job", err)
	}
	ch := api.OpsChange{Action: "retire", Run: active.Summary.OpsRef, Evidence: "case-12"}
	if _, err = r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
		t.Fatal("accepted running work", err)
	}
	r.unknown = "a"
	lost := r.cycle(t, id)
	r.replaceSchedule(t, false)
	ch.Run = lost.Summary.OpsRef
	if _, err = r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrConflict) {
		t.Fatal("skipped an unknown receipt", err)
	}
	if v := r.cycle(t, id); !reflect.DeepEqual(v, lost) || v.Summary.Status != "review" || len(r.calls) != 1 {
		t.Fatal("unknown receipt changed", v.Summary)
	}
	resolve := api.OpsChange{Action: "resolve", Run: ch.Run, Node: "a", Outcome: "success", Evidence: "actual-7"}
	acct, err := r.s.Me(r.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.s.Withdraw(r.admin, withdraw(r.binding)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, acct.Member, r.create(t, "runner", "ops.read", "ops.command", "ssh.read", "ssh.use"), domain.Whole)
	if _, err = r.svc.Preview(r.actor, resolve); !errors.Is(err, access.ErrDenied) {
		t.Fatal("retire granted reconciliation", err)
	}
	r.bind(t, acct.Member, r.create(t, "resolve", "ops.read", "ops.reconcile"), domain.Whole)
	applyOps(t, r.svc, r.actor, resolve)
	ch.Run = r.cycle(t, id).Summary.OpsRef
	applyOps(t, r.svc, r.actor, ch)
	v := r.cycle(t, id)
	if v.Summary.Stopped != 4 || v.Summary.Failed != 0 || v.Results[0].Evidence != "actual-7" ||
		len(v.History) != 6 || v.History[5].Status != "unknown" || v.History[4].Status != "success" || len(r.calls) != 1 {
		t.Fatal("lost prior evidence", v.Summary)
	}
}

func TestOpsRetireDueDuringApply(t *testing.T) {
	r := retirementLab(t)
	ch := r.pauseSchedule(t)
	r.replaceSchedule(t, true)
	due := time.UnixMilli(r.preview(t, ch).Replacement.NextAt)
	r.now = due.Add(-time.Second)
	in := r.impact(t, r.preview(t, ch))
	trusted := r.svc.Trusted
	// Simulate a minute boundary after the first due check, while the
	// writer is still validating the confirmation's target bindings.
	r.svc.Trusted = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.SSHBinding, error) {
		r.now = due
		return trusted(ctx, tx, a, id)
	}
	if _, err := r.svc.Apply(r.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("skipped a due instant during apply", err)
	}
	for range 3 {
		r.worker.Cycle(t.Context())
	}
	page, err := r.svc.List(r.actor)
	if err != nil || page.Ticks[0].Status != "overlap" || page.Ticks[0].Due != due.UnixMilli() || len(page.Runs) != 1 || len(r.calls) != 1 {
		t.Fatal("did not preserve the overlapping tick", err, page.Ticks)
	}
	if v := r.cycle(t, ch.Run.ID); v.Summary.OpsRef != ch.Run || len(v.History) != 1 {
		t.Fatal("partial close", v.Summary)
	}
}

func TestOpsRetireUpgradeNeedsExplicitGrant(t *testing.T) {
	previous := opsmodule.Bundle
	def, err := module.Parse(previous.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	def.Permissions = slices.DeleteFunc(def.Permissions, func(p api.Permission) bool { return p.ID == "ops.retire" })
	previous.Manifest, err = json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	r, member := retirementHosts(t, previous)
	ch := r.pauseSchedule(t)
	r.replaceSchedule(t, true)
	old := r.snapshot(t)
	r.bundles[len(r.bundles)-1] = opsmodule.Bundle
	r.s = newAccounts(t, r.lab)
	if err := r.s.Prepare(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.svc.Runtime = r.runtime()
	r.svc.Trusted = (&ssh.Service{Runtime: r.runtime(), Resolve: r.svc.Resolve}).TrustedBinding
	updated := r.snapshot(t)
	if !reflect.DeepEqual(old.Roles, updated.Roles) || !reflect.DeepEqual(old.Bindings, updated.Bindings) ||
		!reflect.DeepEqual(old.Limits, updated.Limits) || len(updated.Permissions) != len(old.Permissions)+1 {
		t.Fatal("upgrade silently changed existing grants")
	}
	if p := offered(t, updated, "ops.retire"); p.Assignable || p.Delegation != "missing" || p.Version != 1 || p.Scope != "object" || p.Risk != "high" {
		t.Fatal("unexpected catalog", p)
	}
	denied := func() {
		t.Helper()
		a, err := r.s.Me(r.actor)
		if err != nil || !slices.Contains(a.Scoped, "ops.reconcile") || slices.Contains(a.Scoped, "ops.retire") {
			t.Fatal("unexpected authority", err)
		}
		if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrDenied) {
			t.Fatal("existing role gained disposal", err)
		}
	}
	denied()
	if err := r.s.AdoptPermission(t.Context(), "east", "admin", "ops.retire", 1); err != nil {
		t.Fatal(err)
	}
	denied()
	role := r.create(t, "close", "ops.read", "ops.retire")
	scope := nodes.Scope(api.Node{ID: "a", Kind: "server"})
	partial := r.bind(t, member, role, scope)
	if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, access.ErrDenied) {
		t.Fatal("incomplete retirement scope", err)
	}
	if err := r.s.Withdraw(r.admin, withdraw(partial)); err != nil {
		t.Fatal(err)
	}
	full := r.bind(t, member, role, domain.Whole)
	in := r.impact(t, r.preview(t, ch))
	if err := r.s.Withdraw(r.admin, withdraw(full)); err != nil {
		t.Fatal(err)
	}
	denied()
	r.bind(t, member, role, domain.Whole)
	if _, err := r.svc.Apply(r.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("regrant revived a stale disposition", err)
	}
	applyOps(t, r.svc, r.actor, ch)
	if v := r.cycle(t, ch.Run.ID); v.Summary.Stopped != 4 || len(r.calls) != 1 {
		t.Fatal("upgrade did not preserve the original run", v.Summary)
	}
}
