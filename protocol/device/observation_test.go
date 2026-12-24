package device

import (
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"
)

func TestObservationWire(t *testing.T) {
	v := Observation{ID: rand.Text(), Key: "temperature", Sequence: 1, SampledAt: time.Now().UnixMilli(), Quality: "good", Value: json.RawMessage("31.5")}
	if !v.Valid() {
		t.Fatal(v)
	}
	for _, change := range []func(*Observation){
		func(x *Observation) { x.ID = "short" }, func(x *Observation) { x.Key = "../system" }, func(x *Observation) { x.Sequence = 0 },
		func(x *Observation) { x.Sequence = 1 << 53 }, func(x *Observation) { x.SampledAt = -1 }, func(x *Observation) { x.Quality = "live" },
		func(x *Observation) { x.Value = nil }, func(x *Observation) { x.Binding = &Binding{} },
	} {
		invalid := v
		change(&invalid)
		if invalid.Valid() {
			t.Fatal(invalid)
		}
	}
	for _, bad := range []string{`{"space":"other"}`, `{"nodeId":"other"}`, `{"value":{"x":1,"x":2}}`, `{"quality":"good","Quality":"bad"}`} {
		if Decode([]byte(bad), &Observation{}) == nil {
			t.Fatal(bad)
		}
	}
	r := Stored{ID: v.ID, RecordID: rand.Text(), Disposition: "current"}
	if !r.Valid("property", v.ID) || r.Valid("event", v.ID) || r.Valid("property", rand.Text()) {
		t.Fatal("receipt correlation")
	}
	r.Disposition = "event"
	if !r.Valid("event", v.ID) || r.Valid("property", v.ID) {
		t.Fatal("event kind")
	}
	r.Disposition = "history"
	if !r.Valid("event", v.ID) || !r.Valid("property", v.ID) || r.Valid("action", v.ID) {
		t.Fatal("history")
	}
}
