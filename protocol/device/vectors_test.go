package device

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestNodeWireVector(t *testing.T) {
	data, err := os.ReadFile("../../testdata/device-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var vector struct {
		PublicKey, Packet string
		Payload           Request
	}
	if err = json.Unmarshal(data, &vector); err != nil {
		t.Fatal(err)
	}
	key, err := base64.RawURLEncoding.DecodeString(vector.PublicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatal("public fixture")
	}

	signed, err := Parse([]byte(vector.Packet))
	if err != nil {
		t.Fatal(err)
	}
	if typ, id := signed.Lookup(); typ != "device" || id != "synthetic-node-000000001" {
		t.Fatal("wire identity")
	}
	r, err := signed.Verify(key)
	if err != nil || !reflect.DeepEqual(r, vector.Payload) {
		t.Fatal("independent payload", err)
	}
	if r.Check(time.UnixMilli(r.IssuedAt)) != OK || r.Check(time.UnixMilli(r.ExpiresAt)) != Expired {
		t.Fatal("wire lifetime")
	}
}

func TestNoAliasedMembersOrUnboundedDiagnostics(t *testing.T) {
	for _, s := range []string{`{"space":"east","\u017fpace":"west"}`, `{"code":"a","CODE":"b"}`, `{"code":"a","\u0063ode":"b"}`} {
		if Decode([]byte(s), &Enrollment{}) == nil {
			t.Fatal("ambiguous JSON")
		}
	}
	r := Reply(time.Now(), Request{}, Denied)
	if !r.Valid() {
		t.Fatal("minimal denial")
	}
	r.Body = json.RawMessage(`{"reason":"not-for-the-wire"}`)
	if r.Valid() {
		t.Fatal("leaked denial body")
	}
	r.Body = nil
	r.Code = Code("not-in-the-vocabulary")
	if r.Valid() {
		t.Fatal("arbitrary error text")
	}
}
