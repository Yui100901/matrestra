package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/protocol/device"
)

func TestExampleRedactsInputAndStartsFresh(t *testing.T) {
	secret := rand.Text() + "." + rand.Text()
	calls := 0
	send := func(context.Context, []byte) (device.Response, error) {
		calls++
		return device.Response{}, errors.New(secret)
	}
	input := strings.Join([]string{
		`{"op":"connect"}`,
		`{"op":"activate","key":"` + secret + `"}`,
		`{"op":"enroll","enrollment":{"space":"east","typeId":"software","code":"` + secret + `","software":{"releaseId":"r","installationId":"i"}}}`,
		`{"op":"enroll","op":"connect"}`,
		`{"op":"offline","feature":{"key":"edit","capability":1}}`,
	}, "\n")
	var previous string
	for range 2 {
		var raw bytes.Buffer
		if err := run(strings.NewReader(input), &raw, send, true); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(raw.String(), secret) {
			t.Fatal("private input was echoed")
		}
		decoder := json.NewDecoder(&raw)
		for i, want := range []string{"ok", "session_required", "session_required", "invalid_message", "invalid_message", "ok"} {
			var r result
			if err := decoder.Decode(&r); err != nil || r.Code != want {
				t.Fatal("unexpected reply", i, err)
			}
			if i == 0 {
				if len(r.PublicKey) != 43 || previous == r.PublicKey {
					t.Fatal("expected a fresh public key")
				}
				previous = r.PublicKey
			}
			if i == 5 && (r.Allowed == nil || *r.Allowed) {
				t.Fatal("implicit offline grant")
			}
		}
	}
	if calls != 2 {
		t.Fatal("unexpected sends", calls)
	}
}
