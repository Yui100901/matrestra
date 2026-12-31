package nodeagent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"time"

	"github.com/Yui100901/matrestra/internal/nodeagent/metrics"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// One sample in flight, no persisted queue. On transport loss discard
// partial reports. A new session starts a fresh measurement immediately.
func reportLoop(ctx context.Context, c *terminal.Client, generation int64) {
	for seq := int64(1); ctx.Err() == nil; seq++ {
		sampleCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		sample, err := metrics.Read(sampleCtx)
		cancel()
		if err == nil && ctx.Err() == nil {
			send, stop := context.WithTimeout(ctx, 8*time.Second)
			reportSample(send, c, generation, seq, sample)
			stop()
		}
		if !pause(ctx, time.Minute) {
			return
		}
	}
}

func reportSample(ctx context.Context, c *terminal.Client, generation, seq int64, sample metrics.Sample) {
	for _, f := range sample.Fields() {
		if ctx.Err() != nil || c.Generation() != generation || time.Since(time.UnixMilli(sample.At)) > 10*time.Second {
			return
		}
		value, err := json.Marshal(f.Value)
		if err != nil {
			return
		}
		_, err = c.ReportProperty(ctx, device.Observation{ID: rand.Text(), Key: f.Key, Sequence: seq, SampledAt: sample.At, Quality: "good", Value: value})
		if err != nil {
			return
		}
	}
}

func startReporting(ctx context.Context, c *terminal.Client, generation int64) context.CancelFunc {
	report, stop := context.WithCancel(ctx)
	go reportLoop(report, c, generation)
	return stop
}
