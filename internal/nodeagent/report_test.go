package nodeagent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// A failed renewal stops sampling, but a short outage can preserve the
// session. The server rejects a sequence reset inside the same generation.
func TestSameGenerationSamplingAfterLostRenewal(t *testing.T) {
	id := terminal.Identity{ID: rand.Text(), KeyVersion: 1, Capability: 2}
	_, key, _ := ed25519.GenerateKey(nil)
	session := rand.Text()
	seq := make(chan int64, 2)
	renewals := 0
	send := func(ctx context.Context, _ []byte) (device.Response, error) {
		q, _ := terminal.Outbound(ctx)
		now := time.Now()
		r := device.Reply(now, q, device.OK)
		r.DeviceID, r.State, r.KeyVersion, r.Generation = id.ID, "active", 1, 2
		switch q.Operation {
		case "probe":
			r.Generation = 1
			r.Body, _ = json.Marshal(device.Challenge{Nonce: rand.Text(), ExpiresAt: now.Add(time.Minute).UnixMilli()})
			return r, nil
		case "renew":
			renewals++
			if renewals == 1 {
				return device.Response{}, terminal.ErrTransport
			}
		case "property":
			var v device.Observation
			if device.Decode(q.Body, &v) != nil || q.Generation != 2 {
				t.Error("bad observation")
			}
			if v.Key == "disk_status" {
				seq <- v.Sequence
			}
			r.Body, _ = json.Marshal(device.Stored{ID: v.ID, RecordID: rand.Text(), Disposition: "current"})
		case "disconnect":
			r.Generation++
			return r, nil
		case "connect":
		default:
			t.Error("unexpected operation")
		}
		r.Session, r.IdleUntil = session, now.Add(device.SessionIdle).UnixMilli()
		return r, nil
	}
	c, err := terminal.New(id, key, send, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	var samples []int64
	wait := func(ctx context.Context, d time.Duration) bool {
		if d < time.Minute {
			return true
		}
		select {
		case s := <-seq:
			samples = append(samples, s)
			return len(samples) < 2
		case <-ctx.Done():
			return false
		}
	}
	r := runner{client: c, options: terminal.NodeOptions{Metrics: true}, wait: wait, out: io.Discard}
	if err = r.run(ctx); err != nil || renewals != 2 || len(samples) != 2 || samples[1] <= samples[0] {
		t.Fatal("same-generation sample order", samples, renewals, err)
	}
}
