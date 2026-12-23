package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base32"
	"errors"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAuthenticatorBindingAndReplay(t *testing.T) {
	h := rolesFixture(t)
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	second := mustLogin(t, h.s, "east", "admin", testSecret)
	begin := func() api.Enrollment {
		t.Helper()
		x, err := h.s.BeginAuthenticator(h.admin, api.Proof{Password: testSecret})
		if err != nil || x.Secret == "" || x.ExpiresAt != h.now.Add(5*time.Minute).UnixMilli() {
			t.Fatal("begin", err)
		}
		return x
	}
	code := func(x api.Enrollment) string {
		t.Helper()
		v, err := totp.GenerateCode(x.Secret, h.now)
		if err != nil {
			t.Fatal("code generation")
		}
		return v
	}
	enable := func(ctx context.Context, x api.Enrollment) error {
		return h.s.EnableAuthenticator(ctx, api.ActivateAuthenticator{Code: code(x)})
	}
	x := begin()
	if err := enable(second, x); !errors.Is(err, access.ErrDenied) {
		t.Fatal("different session", err)
	}
	if err := h.s.CancelAuthenticator(h.admin, api.Done{OK: true}); err != nil {
		t.Fatal(err)
	}
	if err := enable(h.admin, x); !errors.Is(err, access.ErrDenied) {
		t.Fatal("cancelled", err)
	}
	x = begin()
	h.now = h.now.Add(5 * time.Minute)
	if err := enable(h.admin, x); !errors.Is(err, access.ErrDenied) {
		t.Fatal("expired", err)
	}
	x = begin()
	cmd := sensitive{"target", 2, "update"}
	confirm := func(ctx context.Context, otp string) (api.Ticket, error) {
		return h.s.Confirm(ctx, api.Proof{Password: testSecret, Code: otp}, "target.update", "iam.roles", inspectCommand(cmd))
	}
	prior, err := confirm(second, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := enable(h.admin, x); err != nil {
		t.Fatal(err)
	}
	if status, err := h.s.Authenticator(second); err != nil || !status.Enabled {
		t.Fatal("factor not applied across sessions", err)
	}
	if _, err := h.s.BeginAuthenticator(h.admin, api.Proof{Password: testSecret}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("overwrote active enrollment", err)
	}
	var sealed []byte
	if err := h.db.Read().QueryRow("SELECT ciphertext FROM iam_authenticators").Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	seed, err := base32.StdEncoding.DecodeString(x.Secret)
	if err != nil || bytes.Contains(sealed, seed) || bytes.Contains(sealed, []byte(x.Secret)) {
		t.Fatal("seed storage")
	}
	use := func(ctx context.Context, ticket api.Ticket) error {
		return h.s.Run(ctx, "target.update", "iam.roles", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			return h.s.Consume(ctx, tx, ticket.Token, "target.update", cmd)
		})
	}
	if err := use(second, prior); !errors.Is(err, access.ErrDenied) {
		t.Fatal("pre-enrollment ticket survived", err)
	}
	for _, value := range []string{"", code(x)} {
		if ticket, err := confirm(second, value); !errors.Is(err, access.ErrDenied) || ticket.Token != "" {
			t.Fatal("missing or already used step", err)
		}
	}
	h.now = h.now.Add(time.Minute)
	valid := code(x)
	result := make(chan error, 2)
	for _, ctx := range []context.Context{h.admin, second} {
		go func() {
			ticket, err := confirm(ctx, valid)
			if err == nil {
				err = use(ctx, ticket)
			}
			result <- err
		}()
	}
	count := 0
	for range 2 {
		if err := <-result; err == nil {
			count++
		} else if !errors.Is(err, access.ErrDenied) {
			t.Fatal(err)
		}
	}
	if count != 1 {
		t.Fatal("factor replay", count)
	}
	if err := h.s.DisableAuthenticator(h.admin, api.Proof{Password: testSecret, Code: valid}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replayed disable", err)
	}
	h.now = h.now.Add(time.Minute)
	if err := h.s.DisableAuthenticator(h.admin, api.Proof{Password: testSecret, Code: code(x)}); err != nil {
		t.Fatal(err)
	}
	if status, err := h.s.Authenticator(second); err != nil || status.Enabled {
		t.Fatal("did not disable", err)
	}
}
