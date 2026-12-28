package app

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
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
		return api.SSHMetricPoint{At: at, Mount: "/data", Usage: &api.ServerUsage{Disk: &value}}
	}
	latest := point(90001, 56)
	prior := point(60001, 56)
	qualifies := func(points ...api.SSHMetricPoint) bool { return sustained(points, "disk", limit, policy) }
	if !qualifies(latest, prior) || qualifies(latest) || qualifies(latest, point(60001, 55)) || qualifies(latest, point(30000, 56)) || qualifies(latest, api.SSHMetricPoint{}) {
		t.Fatal("only consecutive, strictly over-threshold readings should trigger")
	}
	prior.Mount = "/"
	if qualifies(latest, prior) {
		t.Fatal("mixed mount episode")
	}
	event := api.SSHMetricEvent{Limit: limit, Metric: "disk", Mount: "/data"}
	sample := &api.SSHServerSample{Disks: []api.SSHDisk{{Mount: "/", TotalBytes: 100, UsedBytes: 56}}}
	if recoveryValue(event, latest.Usage.Disk, sample) != nil {
		t.Fatal("missing mount recovered")
	}
	sample.Disks = append(sample.Disks, api.SSHDisk{Mount: "/data", TotalBytes: 100, UsedBytes: 54})
	if recoveryValue(event, latest.Usage.Disk, sample) != nil {
		t.Fatal("recovered on boundary")
	}
	sample.Disks[1].UsedBytes = 53
	if v := recoveryValue(event, latest.Usage.Disk, sample); v == nil || *v != 53 {
		t.Fatal("recovery used the busiest mount instead of the original mount")
	}
	sample.Unavailable = []string{"disks"}
	if recoveryValue(event, latest.Usage.Disk, sample) != nil {
		t.Fatal("recovered on incomplete sample")
	}
}
