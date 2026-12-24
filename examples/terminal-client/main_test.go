package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"testing"
)

func TestNoProtocolFallbackOrCredentialEcho(t *testing.T) {
	seed := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	for _, item := range []string{`"channel":"ws","url":"https://localhost"`, `"channel":"https","password":"CANARY","url":"https://localhost"`, `"channel":"mqtt","url":"mqtt://localhost"`, `"channel":"wss","url":"https://localhost"`} {
		raw := `{"seed":"` + seed + `","deviceId":"public","capability":1,"keyVersion":1,` + item + `}`
		var out bytes.Buffer
		if err := run(context.Background(), bytes.NewBufferString(raw), &out); err == nil || out.Len() != 0 {
			t.Fatal("unexpected output or fallback")
		}
	}
}
