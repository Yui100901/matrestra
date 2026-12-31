package nodeagent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestCommandProtectsStateAndStopsOnAmbiguousEnrollment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a dedicated ACL")
	}
	ctx := t.Context()
	var b bytes.Buffer
	dir := filepath.Join(t.TempDir(), "node")
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("untrusted server received request") }))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	init := []string{"init", "--state", dir, "--origin", server.URL}
	if err := Command(ctx, init, nil, &b); err != nil {
		t.Fatal(err)
	}
	s, err := load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if Command(ctx, init, nil, &b) == nil {
		t.Fatal("replaced key")
	}
	code := rand.Text() + "." + rand.Text()
	args := []string{"enroll", "--state", dir, "--space", "east", "--type", "builtin.server", "--capability", "1", "--key-version", "1"}
	if err := Command(ctx, append(args, "--code", code), nil, &b); err == nil || strings.Contains(err.Error(), code) {
		t.Fatal("unsafe flag")
	}
	err = Command(ctx, args, strings.NewReader(code), &b)
	if !errors.Is(err, errUnknown) || !strings.Contains(err.Error(), "TLS") {
		t.Fatal("TLS failure", err)
	}
	if !errors.Is(Command(ctx, args, nil, &b), errUnknown) {
		t.Fatal("retried ambiguous enrollment")
	}
	path := filepath.Join(dir, stateName)
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(code)) || strings.Contains(b.String(), code) || strings.Contains(b.String(), base64.StdEncoding.EncodeToString(s.Key)) {
		t.Fatal("credential disclosure")
	}
	if os.Chmod(path, 0644) != nil {
		t.Fatal("chmod")
	}
	if _, err := load(dir); err == nil {
		t.Fatal("unsafe permissions")
	}
	if os.Chmod(path, 0600) != nil || os.WriteFile(path, bytes.Replace(raw, []byte("https"), []byte("httpS"), 1), 0600) != nil {
		t.Fatal("fixture")
	}
	if _, err := load(dir); err == nil || Command(ctx, init, nil, &b) == nil {
		t.Fatal("corrupt state replaced")
	}
}

func TestSessionOutageAndStop(t *testing.T) {
	for _, mode := range []string{"recover", "long", "cancel", "offline", "clock"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Now()
			_, key, _ := ed25519.GenerateKey(nil)
			id := terminal.Identity{ID: rand.Text(), KeyVersion: 1, Capability: 1}
			session := rand.Text()
			var generation int64 = 1
			var probes, renewals, disconnects int
			send := func(ctx context.Context, _ []byte) (device.Response, error) {
				q, _ := terminal.Outbound(ctx)
				r := device.Reply(now, q, device.OK)
				r.DeviceID, r.State, r.KeyVersion, r.Generation = id.ID, "active", 1, generation
				switch q.Operation {
				case "probe":
					probes++
					r.Body, _ = json.Marshal(device.Challenge{Nonce: rand.Text(), ExpiresAt: now.Add(time.Minute).UnixMilli()})
					return r, nil
				case "connect":
					generation++
					r.Generation = generation
				case "renew":
					renewals++
					if mode == "clock" {
						return device.Reply(now, q, device.Expired), nil
					}
					if renewals == 1 {
						return device.Response{}, terminal.ErrTransport
					}
				case "disconnect":
					disconnects++
					r.Generation++
					return r, nil
				default:
					t.Fatal("unexpected operation")
				}
				r.Session, r.IdleUntil = session, now.Add(device.SessionIdle).UnixMilli()
				return r, nil
			}
			client, err := terminal.New(id, key, send, func() time.Time { return now })
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			waits := 0
			wait := func(ctx context.Context, d time.Duration) bool {
				waits++
				if d > time.Minute || waits > 3 {
					t.Fatal("unbounded retry")
				}
				if waits == 2 {
					switch mode {
					case "cancel":
						cancel()
						return pause(ctx, d)
					case "offline":
						generation++
						fallthrough
					case "long":
						now = now.Add(device.SessionIdle)
					}
				}
				now = now.Add(d)
				return waits < 3
			}
			var out bytes.Buffer
			err = (runner{client: client, out: &out, wait: wait}).run(ctx)
			if strings.Contains(out.String(), session) {
				t.Fatal("session logged")
			}
			switch mode {
			case "cancel":
				if err != nil || renewals != 1 || disconnects != 1 {
					t.Fatal("cancel")
				}
			case "recover":
				if err != nil || probes != 1 || renewals != 2 || disconnects != 1 {
					t.Fatal("short recovery")
				}
			case "long":
				if err != nil || probes != 2 || generation != 3 || disconnects != 1 {
					t.Fatal("new challenge")
				}
			case "offline":
				if err == nil || generation != 3 || disconnects != 0 {
					t.Fatal("kick ignored")
				}
			case "clock":
				if err == nil || renewals != 1 {
					t.Fatal("retried clock rejection")
				}
			}
		})
	}
}
