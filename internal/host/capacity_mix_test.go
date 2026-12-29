//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/actions"
	"github.com/Yui100901/matrestra/internal/modules/batches"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	"github.com/Yui100901/matrestra/internal/modules/services"
	service "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/modules/telemetry"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
)

// Keep the staged mixture separate from both the license-only measurements
// and the fault windows. The log adapter supplies synthetic local lines.
type sampleMixer struct {
	batch    *batchLab
	id       string
	logs     *stream.Service
	source   api.LogSource
	readers  []context.Context
	collects atomic.Int32
}

type sampleOperation struct {
	Client                      int
	SentNS, DoneNS              int64
	Reference                   string
	Accepted, Replayed, Settled bool
}
type sampleLog struct {
	Reader         int
	SentNS, DoneNS int64
	Redacted       bool
}
type sampleOverlay struct {
	Properties, Commands []sampleOperation
	Readers              []sampleLog
	Collections          int32
}

func TestCapacityMixedSample(t *testing.T) {
	dir := os.Getenv("MATRESTRA_CAPACITY_MIX_DIR")
	if dir == "" {
		t.Skip("opt-in local mixed sample")
	}
	if !filepath.IsAbs(dir) || os.Mkdir(dir, 0700) != nil {
		t.Fatal("new absolute evidence directory required")
	}
	h, m := newSampleMixer(t)
	runSample(t, dir, sampleBuild(t), 20, h, m)
}

func newSampleMixer(t *testing.T) (*licenseLab, *sampleMixer) {
	h := licenseFixture(t, https.Bundle, wss.Bundle, mqtt.Bundle, telemetry.Bundle, actions.Bundle, batches.Bundle, services.Bundle, logs.Bundle)
	h.bus.Now = time.Now
	inv := nodeService(h.roleLab)
	definition := sensorDefinition()
	definition.Schema.Actions[1].Access = "licensed"
	ty, err := inv.Publish(h.manager, api.PublishNodeType{Definition: definition})
	if err != nil {
		t.Fatal("sensor type")
	}
	h.node = addNode(t, inv, h.manager, ty, "synthetic sensor type")
	policy := sampleFeatures()
	for _, key := range []string{"property.restricted", "action.dim"} {
		policy = append(policy, api.ProductFeature{Key: key, Label: key, Capability: ty.Version, Access: "licensed", Entitlement: "pro", SeatMode: "seat"})
	}
	h.productA = h.submit(t, h.productA, api.ProductChange{Action: "policy", Features: policy})
	b := &batchLab{roleLab: h.roleLab, svc: batchService(h.runtime(), controls(t, h.roleLab))}
	_, b.actor, _ = h.operator(t, "dispatch", "nodes.read", "nodes.manage", "nodes.groups", "batches.read", "batches.run", "actions.read", "actions.run")
	_, b.reviewer, _ = h.operator(t, "reviewer", "nodes.read", "nodes.approve")
	b.reader = b.actor
	m := &sampleMixer{batch: b}
	_, owner, _ := h.operator(t, "collector", "services.read", "logs.read", "logs.create", "logs.collect", "logs.manage")
	for i := range 5 {
		_, reader, _ := h.operator(t, fmt.Sprintf("subscriber%d", i), "services.read", "logs.read")
		m.readers = append(m.readers, reader)
	}
	adapter := stream.Stored(h.runtime(), "services", func(_ context.Context, _ *sql.Tx, _ string, v api.LogSource) (access.ObjectCheck, error) {
		return access.ObjectCheck{Point: "services.read", Target: service.Scope(v.Target)}, nil
	}, func(_ context.Context, _ *sql.Tx, _, _ string, c contract.Cursor) (contract.Batch, error) {
		m.collects.Add(1)
		c.Offset++
		return contract.Batch{Next: c, Lines: []contract.Entry{{Text: "synthetic event"}, {Text: "token=canary"}}}, nil
	})
	m.logs = &stream.Service{Runtime: h.runtime(), Providers: map[string]stream.Adapter{"service": adapter}}
	source := api.LogSource{Name: "sample", Kind: "service", Target: "synthetic", Enabled: true}
	review, err := m.logs.Review(owner, api.LogReview{Source: source})
	if err != nil {
		t.Fatal("log source review")
	}
	m.source, err = m.logs.Apply(owner, api.LogApply{Source: source, Token: review.Token})
	if err != nil {
		t.Fatal("log source")
	}
	return h, m
}

func (m *sampleMixer) group(t *testing.T, n *sampleNetwork) {
	g := api.NodeGroup{Name: "sample group"}
	for _, c := range n.clients[:3] {
		node := c.device.h.node
		g.Members = append(g.Members, api.NodePlacement{ID: node.ID, Revision: node.Revision, SceneRole: "sensor"})
	}
	m.batch.group = saveGroup(t, nodeService(n.lab.roleLab), m.batch.actor, g)
}

func sampleReference(id string) string {
	d := sha256.Sum256([]byte(id))
	return hex.EncodeToString(d[:16])
}

// Prepare reviews before the wave. Queue the mixed SDK calls on the same
// start signal as all heartbeats and the commercial renewal.
func (m *sampleMixer) prepare(t *testing.T, n *sampleNetwork, epoch time.Time, wave int) (*sampleOverlay, []func()) {
	mix := &sampleOverlay{Properties: []sampleOperation{}, Commands: []sampleOperation{}, Readers: []sampleLog{}}
	var jobs []func()
	if wave >= 1 {
		mix.Properties = make([]sampleOperation, len(n.clients))
		for i, c := range n.clients {
			jobs = append(jobs, func() {
				r := &mix.Properties[i]
				value := device.Observation{ID: rand.Text(), Key: "restricted", Sequence: int64(wave), SampledAt: time.Now().Add(-20 * time.Millisecond).UnixMilli(), Quality: "good", Value: json.RawMessage("2"), Binding: &c.binding}
				r.Client, r.Reference, r.SentNS = i, sampleReference(value.ID), time.Since(epoch).Nanoseconds()
				first, err := c.ReportProperty(t.Context(), value)
				r.Accepted = err == nil && !first.Duplicate && first.Disposition == "current"
				retry, err := c.ReportProperty(t.Context(), value)
				r.Replayed = err == nil && retry.Duplicate
				r.Settled = first.Disposition == retry.Disposition
				r.DoneNS = time.Since(epoch).Nanoseconds()
			})
		}
	}
	if wave >= 2 {
		// batchLab.freeze intentionally attempts an unapproved preview.
		// Keep that negative test out of the normal writer measurements.
		inventory := nodeService(n.lab.roleLab)
		frozen, err := inventory.Freeze(m.batch.actor, m.batch.group)
		if err != nil || len(frozen.HighRisk) != 3 {
			t.Fatal("freeze licensed targets")
		}
		approveTargets(t, inventory, m.batch.reviewer, frozen.ID)
		m.batch.request = api.BatchIntent{SnapshotID: frozen.ID, Action: "dim",
			InputsJSON: `{"brightness":60}`, BatchSize: 3, FailureLimit: 1, TimeoutSeconds: 30}
		batch := m.batch.apply(t, m.batch.preview(t))
		if batch.Summary.ApprovedAt < frozen.CreatedAt {
			t.Fatal("missing target approval")
		}
		m.id = batch.Summary.ID
		mix.Commands = make([]sampleOperation, 3)
		for i, c := range n.clients[:3] {
			var op string
			for _, it := range batch.Items {
				if it.NodeID == c.device.h.node.ID && it.Licensed && it.State == "queued" && it.Channel == []string{"https", "wss", "mqtt"}[i] {
					op = it.OperationID
				}
			}
			if op == "" {
				t.Fatal("licensed batch route")
			}
			jobs = append(jobs, func() {
				r := &mix.Commands[i]
				r.Client, r.Reference, r.SentNS = i, sampleReference(op), time.Since(epoch).Nanoseconds()
				defer func() { r.DoneNS = time.Since(epoch).Nanoseconds() }()
				cmd, err := c.PullAction(t.Context())
				if err != nil || cmd == nil || cmd.OperationID != op || cmd.Target != c.device.h.node.ID {
					return
				}
				received, err := c.ReceiveAction(t.Context(), cmd.ActionRef)
				if err != nil || received.State != "received" {
					return
				}
				first, err := c.ReportResult(t.Context(), success(cmd))
				r.Accepted = err == nil && first.State == "succeeded"
				again, err := c.ReportResult(t.Context(), success(cmd))
				r.Replayed = err == nil && again.State == "succeeded"
				next, err := c.PullAction(t.Context())
				r.Settled = err == nil && next == nil
			})
		}
	}
	if wave >= 3 {
		mix.Readers = make([]sampleLog, len(m.readers))
		for i, viewer := range m.readers {
			cursor, err := m.logs.Open(viewer, api.LogRequest{LogRef: m.source.LogRef, Position: "start"})
			if err != nil {
				t.Fatal("log subscription")
			}
			jobs = append(jobs, func() {
				r := &mix.Readers[i]
				r.Reader, r.SentNS = i, time.Since(epoch).Nanoseconds()
				page, err := m.logs.Poll(viewer, cursor)
				r.DoneNS = time.Since(epoch).Nanoseconds()
				r.Redacted = err == nil && len(page.Lines) == 2 && page.Lines[0].Text == "synthetic event" && page.Lines[1].Text == "[已脱敏]"
			})
		}
	}
	return mix, jobs
}

func (m *sampleMixer) settled(t *testing.T, v *sampleOverlay) bool {
	v.Collections = m.collects.Load()
	if len(v.Commands) > 0 {
		batch := m.batch.get(t, m.id)
		if batch.Summary.State != "finished" || batch.Summary.Counts.Succeeded != 3 || len(batch.Items) != 3 {
			return false
		}
		for _, it := range batch.Items {
			if it.Attempts != 1 || it.State != "succeeded" || it.ReceivedAt == 0 {
				return false
			}
		}
	}
	for _, items := range [][]sampleOperation{v.Properties, v.Commands} {
		for _, r := range items {
			if !r.Accepted || !r.Replayed || !r.Settled {
				return false
			}
		}
	}
	for _, r := range v.Readers {
		if !r.Redacted {
			return false
		}
	}
	return (len(v.Readers) == 0 && v.Collections == 0) || (len(v.Readers) == 5 && v.Collections == 1)
}

// Functional smoke only. No timed sample, evidence directory or capacity verdict.
func TestCapacityMixedReceipts(t *testing.T) {
	h, m := newSampleMixer(t)
	keys := h.writeLicense(t, h.issueChange(3)).Keys
	n := prepareNetwork(t, h, keys)
	m.group(t, n)
	_, rows := n.register(t)
	for i, r := range rows {
		if !r.OK || !n.pulse(t.Context(), i, time.Now()).OK {
			t.Fatal("activation or heartbeat")
		}
	}
	before := h.db.Stats().FailedWrites
	mix, jobs := m.prepare(t, n, time.Now(), 3)
	concurrentSample(len(jobs), func(i int) { jobs[i]() })
	if !m.settled(t, mix) || h.db.Stats().FailedWrites != before {
		t.Fatal("mixed business receipts")
	}
}
