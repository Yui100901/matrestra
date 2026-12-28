package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/metrics"
)

func TestMetricsThresholdAndLimits(t *testing.T) {
	limit := api.SSHMetricLimit{High: 55, Low: 54}
	policy := api.SSHMetricsSettings{IntervalSeconds: 30, Consecutive: 2, CPU: limit, Memory: limit, Disk: limit}
	if !validMetrics(policy) {
		t.Fatal("valid policy rejected")
	}
	for _, mutate := range []func(*api.SSHMetricsSettings){
		func(v *api.SSHMetricsSettings) { v.Memory.Low = 55 },
		func(v *api.SSHMetricsSettings) { v.CPU.High = 100 },
		func(v *api.SSHMetricsSettings) { v.Disk.Low = 0 },
		func(v *api.SSHMetricsSettings) { v.IntervalSeconds = 29 },
		func(v *api.SSHMetricsSettings) { v.Consecutive = 11 },
	} {
		v := policy
		mutate(&v)
		if validMetrics(v) {
			t.Fatal("invalid settings accepted", v)
		}
	}
	point := func(at int64, value float64) api.SSHMetricPoint {
		return api.SSHMetricPoint{At: at, Usage: &api.ServerUsage{Memory: &value}}
	}
	latest := point(90001, 56)
	prior := point(60001, 56)
	qualifies := func(points ...api.SSHMetricPoint) bool { return sustained(points, "memory", limit, policy) }
	if !qualifies(latest, prior) || qualifies(latest) || qualifies(latest, point(60001, 55)) || qualifies(latest, point(30000, 56)) || qualifies(latest, api.SSHMetricPoint{}) {
		t.Fatal("only consecutive, strictly over-threshold readings should trigger")
	}
	prior.Status = "maintenance"
	if qualifies(latest, prior) {
		t.Fatal("maintenance counted towards threshold")
	}
}

func TestMountEpisodes(t *testing.T) {
	p := metricPolicy{Config: api.SSHMetricsSettings{Revision: 1, IntervalSeconds: 30, Consecutive: 2, Disk: api.SSHMetricLimit{High: 55, Low: 54}}}
	ids := metrics.Resources{Boot: "boot", Mounts: map[string]string{"/": "1 8:1", "/data": "2 8:2"}}
	open := map[string]mountEvent{}
	at := int64(0)
	step := func(root, data int64, expected int) []mountEvent {
		t.Helper()
		at += 30_000
		disks := []api.SSHDisk{{Mount: "/", TotalBytes: 100, UsedBytes: root}, {Mount: "/data", TotalBytes: 100, UsedBytes: data}}
		var changes []mountEvent
		p.Mounts, changes = advanceMounts(p, at, disks, ids, open)
		if len(changes) != expected {
			t.Fatalf("unexpected mount transitions at %d: %+v", at, changes)
		}
		for _, e := range changes {
			if e.seq != 0 {
				delete(open, e.Mount)
			} else {
				e.seq = at
				open[e.Mount] = e
			}
		}
		return changes
	}
	step(55, 55, 0)
	step(90, 56, 0)
	step(56, 90, 2)
	if len(open) != 2 || open["/"].Triggered != 56 || open["/data"].Triggered != 90 {
		t.Fatal("both disks must alert even when the busiest disk changes")
	}
	step(95, 54, 0)
	step(92, 53, 0)
	if p.Mounts.Entries["/data"].Status != "recovering" {
		t.Fatal("expected a recovery streak below the strict low threshold")
	}
	ids.Mounts["/data"] = ""
	step(95, 20, 0)
	ids.Mounts["/data"] = "2 8:2"
	step(95, 40, 0)
	e := step(96, 39, 1)[0]
	if e.Mount != "/data" || e.Recovered == nil || *e.Recovered != 39 || len(open) != 1 {
		t.Fatal("recovery attributed to wrong mount", e)
	}
	ids.Mounts["/"] = "3 8:3"
	e = step(20, 99, 1)[0]
	if e.EndReason != "mount_changed" || e.Recovered != nil {
		t.Fatal("a new mount must never recover the old one", e)
	}
	at += 30_001
	step(20, 99, 0)
	ids.Boot = "reboot"
	step(20, 99, 0)
	step(20, 99, 1)
	delete(ids.Mounts, "/data")
	_, missing := advanceMounts(p, at+30_000, []api.SSHDisk{{Mount: "/", TotalBytes: 100}}, ids, open)
	if len(missing) != 1 || missing[0].Recovered != nil || missing[0].EndReason != "unmounted" {
		t.Fatal("removed mount reported as recovered", missing)
	}
	open["/"] = mountEvent{seq: 99, SSHMetricEvent: api.SSHMetricEvent{Mount: "/", Metric: "disk", Limit: p.Config.Disk}}
	delete(open, "/data")
	_, legacy := advanceMounts(p, at+30_000, []api.SSHDisk{{Mount: "/", TotalBytes: 100}}, ids, open)
	if len(legacy) != 1 || legacy[0].EndReason != "identity_unknown" || legacy[0].Recovered != nil {
		t.Fatal("legacy event without a kernel identity treated as recovered", legacy)
	}
}
