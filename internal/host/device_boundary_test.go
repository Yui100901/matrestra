package host

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/identity/contract"
	"github.com/Yui100901/matrestra/protocol/device"
)

// This independent test encoder adds only legal JSON whitespace. Compact
// base64url cannot represent every length with a fixed protected header.
func boundaryPacket(t *testing.T, c simulatedDevice, q device.Request, size int) []byte {
	t.Helper()
	header, _ := json.Marshal(map[string]string{"alg": "EdDSA", "kid": "device." + c.invite.Device.ID, "typ": "matrestra-device-v1+jws"})
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	b := base64.RawURLEncoding
	for i := 0; i < 3; i++ {
		h := b.EncodeToString(header)
		n := b.DecodedLen(size - len(h) - 2 - b.EncodedLen(ed25519.SignatureSize))
		if n >= len(raw) && len(h)+b.EncodedLen(n)+2+b.EncodedLen(ed25519.SignatureSize) == size {
			payload := append(raw, bytes.Repeat([]byte{' '}, n-len(raw))...)
			input := h + "." + b.EncodeToString(payload)
			signature := ed25519.Sign(c.key, []byte(input))
			return []byte(input + "." + b.EncodeToString(signature))
		}
		header = append(header, ' ')
	}
	t.Fatal("cannot construct exact test length")
	return nil
}

func TestDeviceEncodedBoundary(t *testing.T) {
	h := deviceFixture(t)
	c := h.issue(t, false)
	c.enroll(t)
	session := c.connect(t)
	ctx := t.Context()
	effects := 0
	effect := func(_ context.Context, _ *sql.Tx, d contract.Subject, q device.Request) (json.RawMessage, device.Code, error) {
		if d.DeviceID != session.DeviceID {
			t.Fatal("subject mismatch")
		}
		effects++
		return json.RawMessage("{}"), device.OK, nil
	}
	for _, op := range []string{"renew", "activate", "heartbeat", "property", "event", "action"} {
		t.Run(op, func(t *testing.T) {
			q := c.use(session, op)
			limit := 16 << 10
			if op == "property" || op == "event" || op == "action" {
				limit = 32 << 10
			}
			prior := effects
			for _, step := range []struct {
				extra int
				want  device.Code
			}{{1, device.TooLarge}, {0, device.OK}, {0, device.Replayed}} {
				size := limit + step.extra
				packet := boundaryPacket(t, c, q, size)
				out, err := h.device.Exchange(ctx, packet, effect)
				if err != nil || len(packet) != size || out.Code != step.want {
					t.Fatalf("size %d code %s, error %v", size, out.Code, err)
				}
				if step.extra == 1 {
					var count int
					if err = h.db.Read().QueryRowContext(ctx, "SELECT count(*) FROM device_receipts WHERE message_id=?", q.ID).Scan(&count); err != nil || count != 0 || effects != prior {
						t.Fatal("over-limit modified state", err)
					}
				}
			}
			if op != "renew" {
				prior++
			}
			if effects != prior {
				t.Fatal("duplicate or missing effect")
			}
		})
	}
}
