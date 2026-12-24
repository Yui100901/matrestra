package terminal

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

func TestObservationReceiptAndSignedRetry(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	id := Identity{ID: rand.Text(), Capability: 2, KeyVersion: 3}
	sample := device.Observation{ID: rand.Text(), Sequence: 4, SampledAt: now.UnixMilli(), Key: "temperature", Quality: "good", Value: json.RawMessage("31")}
	attempts := map[string]bool{}
	record := rand.Text()
	send := func(ctx context.Context, packet []byte) (device.Response, error) {
		signed, err := device.Parse(packet)
		if err != nil {
			t.Fatal(err)
		}
		req, err := signed.Verify(pub)
		if err != nil || attempts[req.ID] || req.Generation != 7 || req.Capability != 2 {
			t.Fatal(req.Operation, err)
		}
		attempts[req.ID] = true
		var v device.Observation
		if device.Decode(req.Body, &v) != nil || v.ID != sample.ID || v.Sequence != sample.Sequence {
			t.Fatal("changed business id")
		}
		if len(attempts) == 1 {
			return device.Response{}, ErrTransport
		}
		resp := device.Reply(now, req, device.OK)
		resp.DeviceID, resp.State, resp.Session, resp.KeyVersion, resp.Generation = id.ID, "active", req.Session, id.KeyVersion, req.Generation
		resp.IdleUntil = now.Add(device.SessionIdle).UnixMilli()
		receipt := device.Stored{ID: v.ID, RecordID: record, Disposition: "current", Duplicate: true}
		if len(attempts) == 3 {
			receipt.ID = rand.Text()
		}
		if req.Operation == "event" {
			receipt.Disposition = "event"
		}
		resp.Body, err = json.Marshal(receipt)
		return resp, err
	}
	c, err := New(id, key, send, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.ReportProperty(t.Context(), sample); !errors.Is(err, ErrSession) {
		t.Fatal(err)
	}
	c.session, c.generation, c.idleUntil = rand.Text(), 7, now.Add(device.SessionIdle).UnixMilli()
	if _, err = c.ReportProperty(t.Context(), sample); !errors.Is(err, ErrTransport) || len(attempts) != 1 {
		t.Fatal(err, len(attempts))
	}
	if v, err := c.ReportProperty(t.Context(), sample); err != nil || !v.Duplicate || v.RecordID != record {
		t.Fatal(v, err)
	}
	if _, err = c.ReportProperty(t.Context(), sample); !errors.Is(err, device.ErrInvalid) {
		t.Fatal(err)
	}
	sample.ID, sample.Key, sample.Value = rand.Text(), "door", json.RawMessage(`{"open":true}`)
	if v, err := c.ReportEvent(t.Context(), sample); err != nil || v.Disposition != "event" {
		t.Fatal(v, err)
	}
	sample.Sequence = -1
	if _, err = c.ReportEvent(t.Context(), sample); !errors.Is(err, device.ErrInvalid) || len(attempts) != 4 {
		t.Fatal("local rejection", err)
	}
}
