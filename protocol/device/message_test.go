package device

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"
)

func TestEnvelope(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	r := NewRequest(now, "probe", 1, 1)
	kid := "device." + rand.Text()
	packet, err := Sign(key, kid, r)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := Parse(packet)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := msg.Verify(pub); err != nil || got.Check(now) != OK || got.ID != r.ID {
		t.Fatal("round trip", err)
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if _, err := msg.Verify(other); err == nil {
		t.Fatal("wrong key")
	}
	if r.Check(now.Add(Lifetime)) != Expired || r.Check(now.Add(-6*time.Second)) != Expired {
		t.Fatal("validity interval")
	}
	if _, err := Parse(append(packet, '\n')); err == nil {
		t.Fatal("folded compact")
	}
	for _, wire := range []string{`{} {}`, `null`, `{"code":"x","code":"y"}`, `{"Space":"1","space":"2"}`, `{"nodeId":"other"}`} {
		if Decode([]byte(wire), &Enrollment{}) == nil {
			t.Fatal("ambiguous message", wire)
		}
	}
}
