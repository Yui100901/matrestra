package host

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
)

func TestSessionSourceAndRevocation(t *testing.T) {
	h, s, admin := withOwner(t)
	login := func(agent string) (context.Context, api.ActiveSession) {
		t.Helper()
		ctx := app.WithSessionSource(t.Context(), agent)
		token, err := s.Login(ctx, api.Login{Space: "east", Handle: "admin", Password: testSecret})
		if err != nil {
			t.Fatal(err)
		}
		ctx = app.WithSession(ctx, token)
		rows, err := s.Sessions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Current {
				if len(row.Marker) != 8 || strings.Contains(token, row.Marker) || strings.Contains(row.ID, row.Marker) {
					t.Fatal("display marker must be independent")
				}
				return ctx, row
			}
		}
		t.Fatal("missing current session")
		return nil, api.ActiveSession{}
	}
	const android = "Mozilla/5.0 (Linux; Android 14; private-device) Chrome/123.0 Safari/537.36"
	first, a := login(android)
	second, b := login(android)
	third, c := login("Mozilla/5.0 (iPhone; CPU iPhone OS 17) Version/17.0 Mobile/15 Safari/604.1")
	_, unknown := login("private-device 192.0.2.10")
	if a.CreatedAt != b.CreatedAt || a.CreatedAt != c.CreatedAt || a.Marker == b.Marker ||
		a.System != "Android" || a.Browser != "Chrome" || b.System != a.System || b.Browser != a.Browser ||
		c.System != "iOS" || c.Browser != "Safari" || unknown.System != "" || unknown.Browser != "" {
		t.Fatal("unexpected session classification")
	}
	rows, err := s.Sessions(admin)
	if err != nil || len(rows) != 5 {
		t.Fatal("session count", len(rows), err)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if seen[r.Marker] || r.Marker == "" || r.ID == b.ID && r.Marker != b.Marker {
			t.Fatal("missing, unstable or duplicate marker")
		}
		seen[r.Marker] = true
	}
	for _, id := range []string{a.Marker, b.ID} {
		if err := s.Revoke(second, api.RevokeSession{ID: id}); !errors.Is(err, app.ErrDenied) {
			t.Fatal("accepted a display value or current session", err)
		}
	}
	if err := s.Revoke(admin, api.RevokeSession{ID: a.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Me(first); !errors.Is(err, app.ErrSession) {
		t.Fatal("revoked session accepted")
	}
	for _, ctx := range []context.Context{admin, second, third} {
		if _, err := s.Me(ctx); err != nil {
			t.Fatal("revoked the wrong session", err)
		}
	}
	west, err := s.CreateSpace(admin, api.CreateSpace{Name: "西侧", Slug: "west"})
	if err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Hour)
	token, err := s.Switch(third, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Me(third); !errors.Is(err, app.ErrSession) {
		t.Fatal("switched cookie still active")
	}
	switched := app.WithSession(t.Context(), token)
	w, err := s.Sessions(switched)
	if err != nil || len(w) != 1 || !w[0].Current || w[0].ExpiresAt != c.ExpiresAt || w[0].ID == c.ID ||
		w[0].System != c.System || w[0].Browser != c.Browser {
		t.Fatal("invalid switched session", err)
	}
	if err := s.Revoke(switched, api.RevokeSession{ID: b.ID}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("cross-space revocation", err)
	}
	h.now = h.now.Add(app.SessionLifetime - time.Hour - time.Minute)
	fresh, _ := login("Mozilla/5.0 (Windows NT 10.0) Chrome/124.0 Edg/124.0")
	h.now = h.now.Add(time.Minute)
	rows, err = s.Sessions(fresh)
	if err != nil || len(rows) != 1 || rows[0].Browser != "Edge" || !rows[0].Current {
		t.Fatal("expired sessions listed", err)
	}
	if err := s.Revoke(fresh, api.RevokeSession{ID: b.ID}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("expired session accepted", err)
	}
}
