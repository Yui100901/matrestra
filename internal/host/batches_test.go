//go:build iot || rooms || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/batches"
	group "github.com/Yui100901/matrestra/internal/modules/batches/app"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/identity"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	nodecontract "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type batchLab struct {
	*roleLab
	svc                     *group.Service
	actor, reviewer, reader context.Context
	grant, approval         api.Binding
	clients                 map[string]*terminal.Client
	group                   api.NodeGroup
	def                     api.NodeType
	request                 api.BatchIntent
	advance                 func(time.Duration)
	send                    terminal.Transport
	stop                    func()
	cutWSS                  func() func()
}

func batchFixture(t *testing.T, count int, mixed, offline bool, extra ...module.Bundle) *batchLab {
	t.Helper()
	bundles := []module.Bundle{catalog.Bundle, nodes.Bundle, identity.Bundle, https.Bundle, wss.Bundle, mqtt.Bundle, telemetry.Bundle, actions.Bundle, batches.Bundle}
	h := featureFixture(t, append(bundles, extra...)...)
	b := &batchLab{roleLab: h, clients: map[string]*terminal.Client{}}
	_, b.actor, b.grant = h.operator(t, "dispatcher", "nodes.types", "nodes.define", "nodes.read", "nodes.create", "nodes.manage", "nodes.groups", "identity.read", "identity.enroll", "actions.read", "actions.run", "actions.high", "batches.read", "batches.run")
	_, b.reviewer, b.approval = h.operator(t, "approver", "nodes.read", "nodes.approve")
	_, b.reader, _ = h.operator(t, "results", "nodes.read", "actions.read", "batches.read")
	b.advance = h.wireClock()
	s := nodeService(h)
	definition := sensorDefinition()
	definition.Schema.Actions[1].RetrySafe = true
	var err error
	b.def, err = s.Publish(b.actor, api.PublishNodeType{Definition: definition})
	if err != nil {
		t.Fatal("definition", err)
	}
	post, addr, roots, stop := startChannel(t, h)
	b.send, b.stop = post, stop
	native := &nativeTest{origin: "wss" + strings.TrimPrefix(addr, "https"), roots: roots}
	b.group.Name = "多路会议灯"
	for i := 0; i < count; i++ {
		n := addNode(t, s, b.actor, b.def, fmt.Sprintf("灯-%d", i+1))
		b.group.Members = append(b.group.Members, api.NodePlacement{ID: n.ID, Revision: n.Revision, SceneRole: "照明"})
		if offline && i == count-1 {
			continue
		}
		x := makeDeviceLab(t, h, b.actor, n).issue(t, false)
		send := func(ctx context.Context, p []byte) (device.Response, error) { return b.send(ctx, p) }
		if mixed && i == 1 {
			link := native.dial(t)
			send = link.Exchange
			b.cutWSS = func() func() {
				identity := b.clients[n.ID].Identity()
				_ = link.Close()
				return func() {
					// A cold start retains the device identity and private key
					// only. Discard the old process and all session state.
					cold, err := terminal.New(identity, x.key, native.dial(t).Exchange, h.bus.Now)
					if err != nil {
						t.Fatal(err)
					}
					b.clients[n.ID] = cold
				}
			}
		}
		if mixed && i == 2 {
			send, _ = new(brokerLab).start(t, h, x.invite)
		}
		c, err := terminal.New(terminal.Identity{KeyVersion: 1, Capability: n.Version}, x.key, send, func() time.Time { return h.bus.Now() })
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Enroll(t.Context(), device.Enrollment{Space: x.h.space, TypeID: n.TypeID, Code: x.invite.Code}); err != nil {
			t.Fatal(err)
		}
		if err := c.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
		b.clients[n.ID] = c
	}
	b.group = saveGroup(t, s, b.actor, b.group)
	b.svc = batchService(h.runtime(), controls(t, h))
	b.freeze(t)
	return b
}
func (b *batchLab) freeze(t *testing.T) {
	t.Helper()
	s := nodeService(b.roleLab)
	f, err := s.Freeze(b.actor, b.group)
	if err != nil {
		t.Fatal(err)
	}
	b.request = api.BatchIntent{SnapshotID: f.ID, Action: "dim", InputsJSON: `{"brightness":60}`, BatchSize: 5, FailureLimit: 1, TimeoutSeconds: 30}
	if len(f.HighRisk) > 0 {
		if _, err = b.svc.Preview(b.actor, b.request); !errors.Is(err, access.ErrDenied) {
			t.Fatal("unapproved freeze", err)
		}
		approveTargets(t, s, b.reviewer, f.ID)
	}
}
func (b *batchLab) preview(t *testing.T) api.Batch {
	t.Helper()
	v, err := b.svc.Preview(b.actor, b.request)
	if err != nil || v.Summary.ID == "" || v.Summary.Counts.Total != int64(len(b.group.Members)) {
		t.Fatal("preview", v.Summary, err)
	}
	return v
}
func (b *batchLab) choice(t *testing.T, v api.Batch) api.BatchApply {
	t.Helper()
	var proof api.Proof
	req := api.BatchApply{Choice: api.BatchChoice{PreviewID: v.Summary.ID}}
	for _, m := range v.Items {
		if m.State == "skipped" {
			req.Choice.Exclude = append(req.Choice.Exclude, m.NodeID)
		} else if m.Risk != "normal" {
			proof = operatorProof()
		}
	}
	ticket, err := b.svc.Review(b.actor, api.BatchReview{Choice: req.Choice, Proof: proof})
	if err != nil {
		t.Fatal("review", err)
	}
	req.Token = ticket.Token
	return req
}
func (b *batchLab) apply(t *testing.T, v api.Batch) api.Batch {
	t.Helper()
	input := b.choice(t, v)
	r, err := b.svc.Apply(b.actor, input)
	if err != nil || r.Summary.ID != v.Summary.ID {
		t.Fatal("apply", err)
	}
	again, err := b.svc.Apply(b.actor, input)
	if err != nil || again.Summary.ID != r.Summary.ID || !slices.Equal(again.Items, r.Items) {
		t.Fatal("duplicate", err)
	}
	return r
}
func (b *batchLab) get(t *testing.T, id string) api.Batch {
	t.Helper()
	r, err := b.svc.Get(b.reader, api.BatchRef{ID: id})
	if err != nil {
		t.Fatal("get", err)
	}
	return r
}
func (b *batchLab) pull(t *testing.T, v api.BatchItem, want bool) *device.Command {
	t.Helper()
	cmd, err := b.clients[v.NodeID].PullAction(t.Context())
	if err != nil || (cmd != nil) != want || cmd != nil && (cmd.OperationID != v.OperationID || cmd.Target != v.NodeID) {
		t.Fatal("poll", v.State, v.Reason, want, cmd != nil, err)
	}
	return cmd
}
func (b *batchLab) tick(t *testing.T) {
	t.Helper()
	b.advance(2 * time.Second)
	if err := b.db.Write(t.Context(), b.svc.Tick); err != nil {
		t.Fatal("tick", err)
	}
}
func (b *batchLab) result(t *testing.T, cmd *device.Command, state string) {
	t.Helper()
	r := success(cmd)
	if state == "failed" {
		r.Execution = device.Execution{Outcome: "failed"}
	}
	if _, err := b.clients[cmd.Target].ReportResult(t.Context(), r); err != nil {
		t.Fatal("result", err)
	}
}

func TestBatchMixedSettlementAndSafeRetry(t *testing.T) {
	b := batchFixture(t, 4, true, true)
	_, single, _ := b.operator(t, "one", "nodes.read", "actions.read", "actions.run")
	if _, err := b.svc.Preview(single, b.request); !errors.Is(err, access.ErrDenied) {
		t.Fatal("single permission", err)
	}
	v := b.preview(t)
	if v.Summary.Counts.Skipped != 1 || v.Summary.Counts.Waiting != 3 {
		t.Fatal(v.Summary)
	}
	if _, err := b.svc.Review(b.actor, api.BatchReview{Choice: api.BatchChoice{PreviewID: v.Summary.ID}, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("implicit partial", err)
	}
	r := b.apply(t, v)
	var commands []*device.Command
	lanes := map[string]bool{}
	for _, item := range r.Items {
		if item.State == "skipped" {
			if item.Reason != "offline" {
				t.Fatal(item.Reason)
			}
			continue
		}
		commands = append(commands, b.pull(t, item, true))
		lanes[item.Channel] = true
	}
	if len(commands) != 3 || len(lanes) != 3 {
		t.Fatal("routes", len(commands), lanes)
	}
	b.result(t, commands[0], "succeeded")
	b.result(t, commands[0], "succeeded")
	b.result(t, commands[1], "failed")
	b.advance(31 * time.Second)
	b.tick(t)
	b.result(t, commands[2], "succeeded")
	r = b.get(t, r.Summary.ID)
	want := api.BatchCounts{Total: 4, Succeeded: 1, Failed: 1, Unknown: 1, Skipped: 1, Retryable: 1}
	if r.Summary.State != "finished" || r.Summary.Reason != "unknown" || r.Summary.Counts != want {
		t.Fatal(r.Summary)
	}
	for _, e := range r.Items {
		t.Logf("batch=%s route=%s operation=%s state=%s late=%s", r.Summary.ID, e.Channel, e.OperationID, e.State, e.LateOutcome)
		if e.State == "unknown" && e.LateOutcome != "succeeded" {
			t.Fatal("lost late result")
		}
	}
	ref := api.BatchRef{ID: r.Summary.ID}
	p, err := b.svc.Retry(b.actor, ref)
	if err != nil || len(p.Items) != 1 || p.Items[0].RetryOf != commands[1].OperationID {
		t.Fatal("retry preview", p.Summary, err)
	}
	other, err := b.svc.Retry(b.actor, ref)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := b.choice(t, other)
	rr := b.apply(t, p)
	if _, err = b.svc.Apply(b.actor, duplicate); err == nil {
		t.Fatal("second retry committed")
	}
	retry := b.pull(t, rr.Items[0], true)
	if retry.Target != commands[1].Target || retry.OperationID == commands[1].OperationID {
		t.Fatal("retry target")
	}
	b.result(t, retry, "succeeded")
	t.Logf("batch=%s retry=%s original=%s", rr.Summary.ID, retry.OperationID, commands[1].OperationID)
	if b.get(t, rr.Summary.ID).Summary.Reason != "success" {
		t.Fatal("retry")
	}
	if b.get(t, r.Summary.ID).Summary.Counts.Retryable != 0 {
		t.Fatal("duplicate retry allowed")
	}
	for _, e := range r.Items {
		if b.clients[e.NodeID] != nil {
			b.pull(t, e, false)
		}
	}
}

func (b *batchLab) restart(t *testing.T) {
	t.Helper()
	b.stop()
	b.reopen()
	b.s = newAccounts(t, b.lab)
	b.advance = b.wireClock()
	b.send, _, _, b.stop = startChannel(t, b.roleLab)
	b.svc = batchService(b.runtime(), controls(t, b.roleLab))
}
func (b *batchLab) change(t *testing.T, v api.Batch, action string) api.Batch {
	t.Helper()
	req := api.BatchControl{ID: v.Summary.ID, Revision: v.Summary.Revision, Action: action}
	o, err := b.svc.Control(b.actor, req)
	if err != nil {
		t.Fatal(action, err)
	}
	if _, err := b.svc.Control(b.actor, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale control", err)
	}
	return o
}
func TestBatchFrozenRevisionWavesAndRevocation(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	inv := nodeService(b.roleLab)
	stale := b.choice(t, b.preview(t))
	b.group.Name = "调整后会议组"
	b.group = saveGroup(t, inv, b.actor, b.group)
	if _, err := b.svc.Apply(b.actor, stale); !errors.Is(err, access.ErrConflict) {
		t.Fatal("changed group", err)
	}
	b.freeze(t)
	b.request.BatchSize = 1
	r := b.apply(t, b.preview(t))
	if r.Summary.Counts.InFlight != 1 || r.Summary.Counts.Waiting != 1 || r.Summary.Waves != 2 {
		t.Fatal(r.Summary)
	}
	b.pull(t, r.Items[1], false)
	frozen := func() string {
		t.Helper()
		var encoded string
		if err := b.db.Read().QueryRowContext(t.Context(),
			"SELECT frozen FROM node_snapshots WHERE id=? AND group_id=?", r.Summary.SnapshotID, b.group.ID).Scan(&encoded); err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	original := frozen()
	n := addNode(t, inv, b.actor, b.def, "后加灯具")
	b.group.Members = append(b.group.Members, api.NodePlacement{ID: n.ID, Revision: n.Revision, SceneRole: "照明"})
	b.group = saveGroup(t, inv, b.actor, b.group)
	if frozen() != original {
		t.Fatal("adding a group member modified a frozen snapshot")
	}
	cmd := b.pull(t, r.Items[0], true)
	b.result(t, cmd, "failed")
	b.tick(t)
	r = b.get(t, r.Summary.ID)
	if r.Summary.State != "paused" || r.Summary.Reason != "threshold" || len(r.Items) != 2 {
		t.Fatal(r.Summary)
	}
	if tasks, err := b.svc.Tasks(b.actor, api.TaskQuery{State: "pending"}); err != nil || len(tasks.Items) != 1 || tasks.Items[0].ID != r.Summary.ID || tasks.Items[0].Status != "paused" {
		t.Fatal("pending tasks", tasks, err)
	} else if p := tasks.Items[0].Batch; p == nil || p.Action != "dim" || p.CurrentWave != 1 || p.Waves != 2 || p.Counts != r.Summary.Counts || !slices.Equal(p.Parameters, []api.BatchParameter{{Key: "brightness", Value: "60", Unit: "%"}}) {
		t.Fatal(p)
	}
	if now := b.get(t, r.Summary.ID); !reflect.DeepEqual(now.Summary, r.Summary) {
		t.Fatal("task list modified batch", now.Summary)
	}
	b.pull(t, r.Items[1], false)
	r = b.change(t, r, "continue")
	if r.Summary.CurrentWave != 2 || r.Items[1].State != "queued" {
		t.Fatal("did not release", r.Summary)
	}
	if err := b.s.Withdraw(b.admin, withdraw(b.grant)); err != nil {
		t.Fatal(err)
	}
	b.pull(t, r.Items[1], false)
	b.tick(t)
	r = b.get(t, r.Summary.ID)
	if r.Summary.State != "finished" || r.Summary.Counts.Failed != 1 || r.Summary.Counts.Skipped != 1 || r.Items[1].Attempts != 0 || len(r.Items) != 2 {
		t.Fatal("revoked", r.Summary)
	}
}
func TestBatchLegacyParameters(t *testing.T) {
	b := batchFixture(t, 2, false, true)
	p := b.preview(t)
	r := b.apply(t, p)
	want := []api.BatchParameter{{Key: "brightness", Value: "60", Unit: "%"}}
	if !slices.Equal(p.Summary.Parameters, want) || !slices.Equal(r.Summary.Parameters, want) {
		t.Fatal(p.Summary, r.Summary)
	}
	if err := b.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE batch_runs SET header=CAST(json_remove(CAST(header AS TEXT),'$.Summary.parameters') AS BLOB) WHERE id=?`, r.Summary.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	list, err := b.svc.List(b.reader, api.BatchQuery{})
	if err != nil || len(list.Items) != 1 || !slices.Equal(list.Items[0].Parameters, want) {
		t.Fatal(list, err)
	}
	page, err := b.svc.Tasks(b.reader, api.TaskQuery{})
	if err != nil || len(page.Items) != 1 || page.Items[0].Batch == nil || !slices.Equal(page.Items[0].Batch.Parameters, want) {
		t.Fatal(page, err)
	}
	if got := b.get(t, r.Summary.ID); !slices.Equal(got.Summary.Parameters, want) {
		t.Fatal(got.Summary)
	}
}

func TestBatchRecoveryBeforeAndAfterIssue(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	b.request.BatchSize = 1
	b.request.PauseBetween = true
	r := b.apply(t, b.preview(t))
	b.restart(t)
	cmd := b.pull(t, r.Items[0], true)
	b.restart(t)
	b.pull(t, r.Items[0], false)
	b.result(t, cmd, "succeeded")
	w := work.NewWorker(b.bus)
	b.svc.Register(w)
	w.OnError = func(err error) { t.Fatal(err) }
	w.Cycle(t.Context())
	b.advance(3 * time.Second)
	w.Cycle(t.Context())
	r = b.get(t, r.Summary.ID)
	if r.Summary.State != "paused" || r.Summary.Reason != "between" || r.Summary.Counts.Waiting != 1 {
		t.Fatal("between", r.Summary)
	}
	r = b.change(t, r, "continue")
	lost := b.pull(t, r.Items[1], true)
	b.restart(t)
	b.advance(31 * time.Second)
	b.tick(t)
	b.pull(t, r.Items[1], false)
	b.result(t, lost, "succeeded")
	r = b.get(t, r.Summary.ID)
	if r.Summary.Counts.Unknown != 1 || r.Summary.Counts.Succeeded != 1 || r.Items[1].Attempts != 1 || r.Items[1].LateOutcome != "succeeded" {
		t.Fatal("replay", r.Summary)
	}
	if _, err := b.svc.Retry(b.actor, api.BatchRef{ID: r.Summary.ID}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("retried unknown", err)
	}
}
func TestBatchPauseAndReceiptAfterModuleStop(t *testing.T) {
	b := batchFixture(t, 3, false, false)
	b.request.BatchSize = 2
	r := b.apply(t, b.preview(t))
	cmd := b.pull(t, r.Items[0], true)
	r = b.change(t, r, "pause")
	if r.Summary.State != "draining" {
		t.Fatal(r.Summary)
	}
	b.activate(t, "batches", false)
	b.pull(t, r.Items[1], false)
	b.result(t, cmd, "succeeded")
	b.activate(t, "batches", true)
	b.tick(t)
	r = b.get(t, r.Summary.ID)
	if r.Summary.State != "finished" || r.Summary.Counts.Skipped != 2 || r.Summary.Counts.Succeeded != 1 {
		t.Fatal(r.Summary)
	}
	b.pull(t, r.Items[2], false)
}
func TestBatchActionParametersApprovalAndStop(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	original := b.request
	b.request.InputsJSON = `{"brightness":150}`
	if v := b.preview(t); v.Summary.Counts.Skipped != 2 || v.Items[0].Reason != "invalid" {
		t.Fatal("parameters", v.Summary)
	}
	b.request = original
	b.request.Routes = []api.BatchRoute{{NodeID: b.group.Members[0].ID, EndpointID: "outside"}}
	if v := b.preview(t); v.Summary.Counts.Skipped != 1 || v.Items[0].Reason != "route" {
		t.Fatal("gateway", v.Summary)
	}
	b.request = original
	p := b.preview(t)
	if p.Items[0].Risk != "normal" {
		t.Fatal("unexpected risk", p.Items[0].Risk)
	}
	if _, err := b.svc.Apply(b.actor, api.BatchApply{Choice: api.BatchChoice{PreviewID: p.Summary.ID}}); err == nil {
		t.Fatal("missing impact consent")
	}
	ordinary := b.choice(t, p)
	other := b.preview(t)
	ordinary.Choice.PreviewID = other.Summary.ID
	if _, err := b.svc.Apply(b.actor, ordinary); err == nil {
		t.Fatal("consent applied to another preview")
	}
	b.pull(t, p.Items[0], false)
	r := b.apply(t, p)
	cmd := b.pull(t, r.Items[0], true)
	r = b.change(t, r, "stop")
	b.pull(t, r.Items[1], false)
	b.result(t, cmd, "succeeded")
	if v := b.get(t, r.Summary.ID); v.Summary.Counts.Skipped != 1 || v.Summary.Counts.Succeeded != 1 || v.Summary.Reason != "stopped" {
		t.Fatal("stop", v.Summary)
	}
	b.request.Action, b.request.InputsJSON = "reset", "{}"
	p = b.preview(t)
	if p.Items[0].Risk != "high" {
		t.Fatal("unexpected risk", p.Items[0].Risk)
	}
	choice := api.BatchChoice{PreviewID: p.Summary.ID}
	if _, err := b.svc.Review(b.actor, api.BatchReview{Choice: choice}); err == nil {
		t.Fatal("approved reset without identity")
	}
	if _, err := b.svc.Apply(b.actor, api.BatchApply{Choice: choice, Token: ordinary.Token}); err == nil {
		t.Fatal("ordinary confirmation authorized a reset")
	}
	b.pull(t, p.Items[0], false)
	r = b.apply(t, p)
	cmd = b.pull(t, r.Items[0], true)
	b.result(t, cmd, "failed")
	if err := b.s.Withdraw(b.admin, withdraw(b.approval)); err != nil {
		t.Fatal(err)
	}
	b.pull(t, r.Items[1], false)
	v := b.get(t, r.Summary.ID)
	if v.Summary.Counts.Retryable != 0 || v.Summary.Counts.Skipped != 1 || v.Summary.Counts.Failed != 1 {
		t.Fatal("risk", v.Summary)
	}
}

func TestBatchPartialObjectAuthorityAndAudit(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	m, runner, _ := b.operator(t, "partial", "nodes.read", "nodes.manage", "nodes.groups", "batches.read", "batches.run", "actions.read")
	b.actor = runner
	first := b.group.Members[0]
	b.bind(t, m, b.create(t, "first-only", "actions.read", "actions.run"), nodecontract.Scope(api.Node{ID: first.ID, Kind: b.def.Kind}))
	b.freeze(t)
	p := b.preview(t)
	if p.Summary.Counts.Skipped != 1 || p.Items[1].Reason != "denied" || p.Items[0].NodeID != first.ID {
		t.Fatal("authorization", p.Items)
	}
	if _, err := b.svc.Review(b.actor, api.BatchReview{Choice: api.BatchChoice{PreviewID: p.Summary.ID, Exclude: []string{first.ID}}, Proof: operatorProof()}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("forged exclusion", err)
	}
	r := b.apply(t, p)
	b.pull(t, r.Items[1], false)
	b.result(t, b.pull(t, r.Items[0], true), "succeeded")
	if b.get(t, r.Summary.ID).Summary.Counts != (api.BatchCounts{Total: 2, Skipped: 1, Succeeded: 1}) {
		t.Fatal("totals")
	}
	_, limited, _ := b.operator(t, "limited", "nodes.read", "batches.read")
	if page, err := b.svc.Tasks(limited, api.TaskQuery{}); !errors.Is(err, access.ErrDenied) || len(page.Items) != 0 {
		t.Fatal("limited task list", page, err)
	}
	if _, err := b.svc.Get(limited, api.BatchRef{ID: r.Summary.ID}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("incomplete reader", err)
	}
	if page, err := b.svc.List(limited, api.BatchQuery{}); err != nil || len(page.Items) != 0 {
		t.Fatal("disclosed", page, err)
	}
	for action, target := range map[string]string{"batches.target.succeeded": r.Items[0].OperationID, "batches.exclude.denied": r.Items[1].NodeID} {
		var count int
		if err := b.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM audit_records WHERE cause=? AND action=? AND target=?", r.Summary.ID, action, target).Scan(&count); err != nil || count != 1 {
			t.Fatal("audit", action, count, err)
		}
	}
}

func TestBatchRetryRechecksLatestBeforeNextWave(t *testing.T) {
	b := batchFixture(t, 2, false, false)
	b.request.BatchSize = 1
	b.request.FailureLimit = 3
	r := b.apply(t, b.preview(t))
	for _, item := range r.Items {
		b.result(t, b.pull(t, item, true), "failed")
		b.tick(t)
	}
	p, err := b.svc.Retry(b.actor, api.BatchRef{ID: r.Summary.ID})
	if err != nil {
		t.Fatal(err)
	}
	rr := b.apply(t, p)
	second := rr.Items[1]
	n := api.Node{ID: second.NodeID, Revision: second.NodeRevision, Version: second.Capability}
	manual := submitAction(t, controls(t, b.roleLab), b.actor, dim(n))
	b.result(t, b.pull(t, api.BatchItem{NodeID: second.NodeID, OperationID: manual.ID}, true), "succeeded")
	b.result(t, b.pull(t, rr.Items[0], true), "succeeded")
	b.tick(t)
	b.pull(t, second, false)
	if v := b.get(t, rr.Summary.ID).Items[1]; v.State != "skipped" || v.Attempts != 0 || v.Reason != "changed" {
		t.Fatal("superseded", v)
	}
}

// Exercise a release that cannot fit into one bounded transaction.
func TestBatchLargeWaveStaysTogether(t *testing.T) {
	if testing.Short() {
		t.Skip("multi-device HTTPS fixture")
	}
	b := batchFixture(t, 34, false, false)
	b.request.BatchSize = 33
	b.request.TimeoutSeconds = 120
	b.request.PauseBetween = true
	r := b.apply(t, b.preview(t))
	if r.Summary.CurrentWave != 1 || r.Summary.Waves != 2 || r.Summary.Counts.InFlight != 32 || r.Summary.Counts.Waiting != 2 {
		t.Fatal(r.Summary)
	}
	first := r.Items[0]
	b.result(t, b.pull(t, first, true), "succeeded")
	b.pull(t, r.Items[32], false)
	if v := b.get(t, r.Summary.ID); v.Summary.Counts.Waiting != 2 {
		t.Fatal("read caused delivery", v.Summary)
	}
	b.tick(t)
	r = b.get(t, r.Summary.ID)
	if r.Summary.CurrentWave != 1 || r.Summary.Counts.Waiting != 1 || r.Summary.Counts.InFlight != 32 {
		t.Fatal(r.Summary)
	}
	b.pull(t, r.Items[33], false)
	for _, e := range r.Items[1:33] {
		b.result(t, b.pull(t, e, true), "succeeded")
	}
	b.tick(t)
	r = b.get(t, r.Summary.ID)
	if r.Summary.State != "paused" || r.Summary.Reason != "between" || r.Summary.Counts.Succeeded != 33 {
		t.Fatal(r.Summary)
	}
	b.pull(t, r.Items[33], false)
	r = b.change(t, r, "continue")
	b.result(t, b.pull(t, r.Items[33], true), "succeeded")
	if v := b.get(t, r.Summary.ID); v.Summary.Counts.Succeeded != 34 || v.Summary.Reason != "success" {
		t.Fatal(v.Summary)
	}
}
