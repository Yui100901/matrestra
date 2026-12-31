//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/internal/nodeagent/metrics"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// Short, deliberately accelerated loopback comparison for #586. No remote
// endpoint, real credentials or production data. Never use this as a soak
// result or as a sustained capacity limit.
func TestNodeAgentBaseline(t *testing.T) {
	period := time.Second
	switch os.Getenv("MATRESTRA_NODE_BASELINE") {
	case "1":
	case "fast":
		period = 500 * time.Millisecond
	default:
		t.Skip("set MATRESTRA_NODE_BASELINE=1 to measure the local fixture")
	}
	h := nodeLicenseLab(t)
	h.bus.Now = time.Now
	send, _, _, _ := startChannel(t, h.roleLab)
	key := h.writeLicense(t, h.issueChange(1)).Keys[0]
	holder := h.online(t, send, "对照软件", key)
	ctx := t.Context()
	if _, err := holder.Heartbeat(ctx, holder.binding); err != nil {
		t.Fatal(err)
	}
	agents := make([]*terminal.Client, 4)
	for i := range agents {
		agents[i] = enrollServer(t, h, send, fmt.Sprintf("基线节点 %d", i+1))
	}
	t.Logf("build=%s %s %s/%s procs=%d nodes=%d period=%s", sampleBuild(t), runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.GOMAXPROCS(0), len(agents), period)
	runtime.GC()
	nodeWindow(t, h, "before", holder, nil, period)
	options := terminal.NodeOptions{Metrics: true, Diagnostics: true}
	for _, c := range agents {
		if err := c.ConnectNode(ctx, 0, options); err != nil {
			t.Fatal(err)
		}
	}
	nodeWindow(t, h, "active", holder, agents, period)
	for _, c := range agents {
		if err := c.Disconnect(ctx); err != nil {
			t.Fatal(err)
		}
	}
	nodeWindow(t, h, "after", holder, nil, period)

	// Measure a synchronized burst separately from the periodic traffic.
	times := make([]time.Duration, 25*len(agents))
	var slowest time.Duration
	for round := range 25 {
		start := time.Now()
		concurrentSample(len(agents), func(i int) {
			sent := time.Now()
			if err := agents[i].ConnectNode(ctx, 0, options); err != nil {
				t.Error("reconnect", err)
			}
			times[round*len(agents)+i] = time.Since(sent)
		})
		slowest = max(slowest, time.Since(start))
		for _, c := range agents {
			if err := c.Disconnect(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("burst concurrent=%d slowest wave=%v", len(agents), slowest)
	nodeLatency(t, "reconnect", times)
}

func nodeLatency(t *testing.T, label string, elapsed []time.Duration) {
	t.Helper()
	if len(elapsed) == 0 {
		return
	}
	slices.Sort(elapsed)
	p := func(percent int) time.Duration {
		return elapsed[(len(elapsed)*percent+99)/100-1].Round(time.Microsecond)
	}
	t.Logf("%s n=%d p95=%v p99=%v max=%v", label, len(elapsed), p(95), p(99), p(100))
}

func nodeBacklog(t *testing.T, h *licenseLab) int {
	t.Helper()
	var n int
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT
 (SELECT count(*) FROM jobs WHERE state IN ('queued','leased','review','verify')) +
 (SELECT count(*) FROM outbox WHERE state IN ('pending','review')) +
 (SELECT count(*) FROM ops_diagnostics WHERE status IN ('queued','offered','running'))`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func nodeWindow(t *testing.T, h *licenseLab, name string, holder wireSeat, agents []*terminal.Client, period time.Duration) {
	t.Helper()
	const waves = 100
	ctx := t.Context()
	var heartbeat, renewal [waves]time.Duration
	agentRenew := make([]time.Duration, waves*len(agents))
	pull, sample := make([]time.Duration, len(agentRenew)), make([]time.Duration, len(agentRenew))
	begin := resourcesAt(t, h)
	peak := nodeBacklog(t, h)
	late := 0
	start := time.Now()
	for wave := range waves {
		concurrentSample(1+len(agents), func(i int) {
			if i == 0 {
				sent := time.Now()
				err := holder.Renew(ctx)
				renewal[wave] = time.Since(sent)
				if err != nil {
					t.Error("software renewal", err)
					return
				}
				sent = time.Now()
				lease, err := holder.Heartbeat(ctx, holder.binding)
				heartbeat[wave] = time.Since(sent)
				if err != nil || lease.Binding != holder.binding || lease.ExpiresAt-lease.RefreshedAt != device.SeatLifetime.Milliseconds() {
					t.Error("software heartbeat", err)
				}
				return
			}
			c, j := agents[i-1], wave*len(agents)+i-1
			sent := time.Now()
			err := c.Renew(ctx)
			agentRenew[j] = time.Since(sent)
			if err != nil {
				t.Error("agent renewal", err)
				return
			}
			var v device.DiagnosticReply
			sent = time.Now()
			err = c.Invoke(ctx, "diagnostic", device.DiagnosticRequest{Mode: "pull"}, &v)
			pull[j] = time.Since(sent)
			if err != nil || v.Status != "idle" {
				t.Error("unexpected diagnostic response", err)
				return
			}
			sent = time.Now()
			err = nodeSample(ctx, c, int64(wave+1))
			sample[j] = time.Since(sent)
			if err != nil {
				t.Error("agent sample", err)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
		peak = max(peak, nodeBacklog(t, h))
		if remaining := time.Until(start.Add(time.Duration(wave+1) * period)); remaining > 0 {
			select {
			case <-time.After(remaining):
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		} else {
			late++
		}
	}
	elapsed := time.Since(start)
	end := resourcesAt(t, h)
	if begin.CPUUS < 0 || end.CPUUS < begin.CPUUS || begin.ResidentBytes < 0 || end.ResidentBytes < 0 || end.FailedWrites != begin.FailedWrites {
		t.Fatal("invalid resource counters or failed writes")
	}
	v, err := holder.Subscription(ctx, holder.ref)
	if err != nil || v.Binding != holder.binding || v.SeatUntil <= v.AsOf {
		t.Fatal("lost seat", err)
	}
	var occupied int
	if err := h.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM license_leases WHERE expires_at>?", v.AsOf).Scan(&occupied); err != nil || occupied != 1 {
		t.Fatal("unexpected seat count", occupied, err)
	}
	t.Logf("%s elapsed=%s late=%d cpu=%.2f%% rss=%d->%d handles=%d->%d db_delta=%d wal_delta=%d writer_waits=%d wait=%s sampled_backlog_peak=%d",
		name, elapsed, late, 100*float64(end.CPUUS-begin.CPUUS)/float64(elapsed.Microseconds()), begin.ResidentBytes, end.ResidentBytes,
		begin.Handles, end.Handles, end.DatabaseBytes-begin.DatabaseBytes, end.WALBytes-begin.WALBytes,
		end.WriterWaits-begin.WriterWaits, time.Duration(end.WriterWaitNS-begin.WriterWaitNS), peak)
	nodeLatency(t, name+" software renew", renewal[:])
	nodeLatency(t, name+" heartbeat", heartbeat[:])
	nodeLatency(t, name+" agent renew", agentRenew)
	nodeLatency(t, name+" diagnostic poll", pull)
	nodeLatency(t, name+" collect+report", sample)
}

func nodeSample(ctx context.Context, c *terminal.Client, seq int64) error {
	s, err := metrics.Read(ctx)
	if err != nil {
		return err
	}
	fields := s.Fields()
	if len(fields) != 8 {
		return errors.New("incomplete system counters")
	}
	for _, f := range fields {
		value, err := json.Marshal(f.Value)
		if err != nil {
			return err
		}
		r, err := c.ReportProperty(ctx, device.Observation{ID: rand.Text(), Key: f.Key, Value: value, Sequence: seq, SampledAt: s.At, Quality: "good"})
		if err != nil {
			return err
		}
		if r.Duplicate || r.Disposition != "current" {
			return errors.New("observation not current")
		}
	}
	return nil
}
