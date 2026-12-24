//go:build (iot || rooms || complete) && capacity

package host

import (
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

// Opt-in because this enrolls 500 distinct terminals through real loopback TLS.
func TestBatchCapacity(t *testing.T) {
	b := batchFixture(t, 500, false, false)
	b.request.TimeoutSeconds = 180
	for _, size := range []int64{5, 500} {
		b.request.BatchSize = size
		start := time.Now()
		preview := b.preview(t)
		t.Log("wave", size, "preview", time.Since(start))
		start = time.Now()
		input := b.choice(t, preview)
		t.Log("review", time.Since(start))
		start = time.Now()
		r, err := b.svc.Apply(b.actor, input)
		if err != nil {
			t.Fatal("apply", err)
		}
		t.Log("accepted", time.Since(start), r.Summary.Counts)
		if r.Summary.Counts.Total != 500 || r.Summary.Counts.InFlight > size {
			t.Fatal(r.Summary)
		}
		if size == 500 {
			for i := 0; i < 20 && r.Summary.Counts.Waiting > 0; i++ {
				b.tick(t)
				r = b.get(t, r.Summary.ID)
			}
			if r.Summary.CurrentWave != 1 || r.Summary.Counts.InFlight != 500 {
				t.Fatal(r.Summary)
			}
		}
		start = time.Now()
		r = b.change(t, r, "stop")
		if r.Summary.Counts != (api.BatchCounts{Total: 500, Skipped: 500}) {
			t.Fatal("stop", r.Summary)
		}
		for _, v := range r.Items {
			if v.Attempts != 0 || v.SentAt != 0 {
				t.Fatal("unexpected dispatch", v.OperationID)
			}
		}
		t.Log("stopped", time.Since(start), r.Summary.Counts)
	}
}
