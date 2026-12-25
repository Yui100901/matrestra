package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/notes"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func clearRootEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"MATRESTRA_ROOT_PASSWORD", "ADMIN_PASSWORD"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstallationRootBootstrap(t *testing.T) {
	for _, mode := range []string{"random", "native", "legacy"} {
		t.Run(mode, func(t *testing.T) {
			clearRootEnv(t)
			ctx := t.Context()
			h := newLab(t)
			s := newAccounts(t, h)
			dir := t.TempDir()
			path := filepath.Join(dir, initialRootFile)
			var log bytes.Buffer
			install := func() error { return provisionRoot(ctx, s, dir, false, &log) }
			secret := testSecret
			switch mode {
			case "random":
				if err := os.WriteFile(path, []byte("unrelated"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := install(); err == nil {
					t.Fatal("existing credential file replaced")
				}
				if b, err := os.ReadFile(path); err != nil || string(b) != "unrelated" {
					t.Fatal("existing file changed")
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			case "native":
				t.Setenv("MATRESTRA_ROOT_PASSWORD", testSecret+"\n")
				if err := install(); err == nil || strings.Contains(err.Error(), testSecret) {
					t.Fatal("multiline input accepted or disclosed")
				}
				t.Setenv("MATRESTRA_ROOT_PASSWORD", "short")
				if err := install(); err == nil || strings.Contains(err.Error(), "short") {
					t.Fatal("invalid input accepted or disclosed")
				}
				t.Setenv("ADMIN_PASSWORD", testSecret+"-ignored")
				t.Setenv("MATRESTRA_ROOT_PASSWORD", secret)
			case "legacy":
				t.Setenv("ADMIN_PASSWORD", secret)
			}
			if status, err := s.Setup(ctx); err != nil || status.Initialized {
				t.Fatal("partial installation", err)
			}
			if err := install(); err != nil {
				t.Fatal(err)
			}
			if mode == "random" {
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				secret = strings.TrimSpace(string(b))
				info, err := os.Stat(path)
				if err != nil || len(secret) < 20 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
					t.Fatal("insecure generated credential")
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			if log.Len() == 0 || strings.Contains(log.String(), secret) || os.Getenv("MATRESTRA_ROOT_PASSWORD") != "" || os.Getenv("ADMIN_PASSWORD") != "" {
				t.Fatal("secret disclosure")
			}
			if _, err := s.IssueCode(ctx); !errors.Is(err, app.ErrClosed) {
				t.Fatal("code after installation", err)
			}
			h.reopen()
			s = newAccounts(t, h)
			t.Setenv("MATRESTRA_ROOT_PASSWORD", "bad")
			if err := install(); err != nil {
				t.Fatal("re-read initial password", err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("password file reissued or injected value persisted")
			}
			if err := s.InstallRoot(ctx, secret+"-ignored", true); !errors.Is(err, app.ErrClosed) {
				t.Fatal("repeated installation", err)
			}
			root := mustLogin(t, s, "default", "root", secret)
			me, err := s.Me(root)
			if err != nil || !me.Member.InstallationRoot || me.MustChange || !me.PasswordChangeRecommended || !slices.Contains(me.Permissions, "platform.modules") || !slices.Contains(me.Permissions, "platform.audit") {
				t.Fatal("initial permissions", err)
			}
			if mode != "legacy" {
				if err := s.SkipPasswordPrompt(root); err != nil {
					t.Fatal(err)
				}
				again, err := s.Me(mustLogin(t, s, "default", "root", secret))
				if err != nil || again.PasswordChangeRecommended {
					t.Fatal("skip did not persist", err)
				}
			}
			next := secret + "-changed"
			if err := s.ChangePassword(root, api.PasswordChange{Current: secret, Next: next}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Me(root); !errors.Is(err, app.ErrSession) {
				t.Fatal("stale session", err)
			}
			if _, err := s.Login(ctx, api.Login{Space: "default", Handle: "root", Password: secret}); !errors.Is(err, app.ErrSession) {
				t.Fatal("old password accepted", err)
			}
			changed, err := s.Me(mustLogin(t, s, "default", "root", next))
			if err != nil || changed.PasswordChangeRecommended {
				t.Fatal("change did not dismiss prompt", err)
			}
		})
	}
}

func TestInstallationRootManualAndFrozen(t *testing.T) {
	ctx := t.Context()
	h := newLab(t)
	s := newAccounts(t, h)
	if _, err := s.IssueCode(ctx); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(app.CodeLifetime)
	if err := s.InstallRoot(ctx, testSecret, false); !errors.Is(err, app.ErrClosed) {
		t.Fatal("expired code changed installation mode", err)
	}
	if err := h.db.Write(ctx, app.ExpireRestored); err != nil {
		t.Fatal(err)
	}
	if err := s.InstallRoot(ctx, testSecret, true); !errors.Is(err, app.ErrClosed) {
		t.Fatal("restored uninitialized instance", err)
	}
	if _, err := s.IssueCode(ctx); err != nil {
		t.Fatal(err)
	}
	frozen := newLab(t)
	f := newAccounts(t, frozen)
	if err := frozen.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE platform_instance SET frozen=1 WHERE id=1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.InstallRoot(ctx, testSecret, true); !errors.Is(err, app.ErrClosed) {
		t.Fatal("frozen install", err)
	}
}

func TestInstallationRootCollision(t *testing.T) {
	clearRootEnv(t)
	h, s, admin := withOwner(t)
	other, err := s.CreateSpace(admin, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Switch(admin, api.SwitchSpace{ID: other.ID})
	if err != nil {
		t.Fatal(err)
	}
	west := app.WithSession(t.Context(), token)
	if _, err := s.AddMember(west, api.AddMember{Kind: "person", Handle: "RoOt", DisplayName: "同名成员", InitialPassword: testSecret}); err != nil {
		t.Fatal(err)
	}
	ordinary := mustLogin(t, s, "west", "root", testSecret)
	if err := s.SkipPasswordPrompt(ordinary); !errors.Is(err, app.ErrDenied) {
		t.Fatal("temporary password skipped", err)
	}
	path := t.TempDir()
	if err := provisionRoot(t.Context(), s, path, true, io.Discard); err == nil {
		t.Fatal("upgraded a namesake")
	}
	if _, err := os.Stat(filepath.Join(path, initialRootFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("orphan credential")
	}
	var n int
	if err := h.db.Read().QueryRow("SELECT count(*) FROM principals").Scan(&n); err != nil || n != 2 {
		t.Fatal("partial installation", n, err)
	}
	if me, err := s.Me(ordinary); err != nil || !me.MustChange || me.Member.InstallationRoot || len(me.Permissions) != 0 {
		t.Fatal("namesake gained authority", err)
	}
	if ok, err := s.RootPending(t.Context(), true); err != nil || !ok {
		t.Fatal("failed installation consumed", err)
	}
}

func TestInstallationRootExistingSpacesAndProtection(t *testing.T) {
	ctx := t.Context()
	h, s, admin := withOwner(t)
	before, err := s.Me(admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSpace(admin, api.CreateSpace{Slug: "west", Name: "西侧"}); err != nil {
		t.Fatal(err)
	}
	if err := s.InstallRoot(ctx, testSecret, false); !errors.Is(err, app.ErrClosed) {
		t.Fatal("implicit takeover", err)
	}
	if err := s.InstallRoot(ctx, testSecret, true); err != nil {
		t.Fatal(err)
	}
	after, err := s.Me(admin)
	if err != nil || after.Member != before.Member || !slices.Equal(after.Permissions, before.Permissions) || after.PasswordChangeRecommended {
		t.Fatal("administrator changed", err)
	}
	if err := s.SkipPasswordPrompt(admin); !errors.Is(err, app.ErrDenied) {
		t.Fatal("non-root dismissed prompt", err)
	}
	root := mustLogin(t, s, "west", "root", testSecret)
	if _, err := s.CreateSpace(root, api.CreateSpace{Slug: "north", Name: "北侧"}); err != nil {
		t.Fatal("root as creator", err)
	}
	if _, err := s.CreateSpace(admin, api.CreateSpace{Slug: "south", Name: "南侧"}); err != nil {
		t.Fatal("ordinary creator", err)
	}
	me, err := s.Me(root)
	if err != nil || len(me.Spaces) != 4 {
		t.Fatal("missing spaces", err)
	}
	for _, space := range me.Spaces {
		token, err := s.Switch(root, api.SwitchSpace{ID: space.ID})
		if err != nil {
			t.Fatal(err)
		}
		root = app.WithSession(ctx, token)
		acct, err := s.Me(root)
		if err != nil || !acct.Member.InstallationRoot || !slices.Equal(acct.Permissions, me.Permissions) {
			t.Fatal("lost authority after switch", err)
		}
	}
	east := mustLogin(t, s, "east", "root", testSecret)
	seat, err := s.Me(east)
	if err != nil {
		t.Fatal(err)
	}
	rh := &roleLab{lab: h, s: s, admin: east}
	r := rh.builtin(t, "installation_root")
	snapshot := rh.snapshot(t)
	if len(snapshot.Permissions) != len(r.Permissions) {
		t.Fatal("incomplete catalog")
	}
	if err := s.UpdateMember(admin, api.UpdateMember{ID: seat.Member.ID, Revision: seat.Member.Revision}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("disabled root", err)
	}
	if _, err := s.CopyRole(east, api.RoleCopy{ID: r.ID, Name: "另一席", Revision: r.Revision}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("copied root", err)
	}
	g := grant(after.Member, r, domain.Whole)
	if _, err := s.Grant(east, g); !errors.Is(err, app.ErrDenied) {
		t.Fatal("assigned root", err)
	}
	if _, err := s.PreviewChange(east, api.RoleChange{Revision: snapshot.Revision, Grant: &g}); !errors.Is(err, app.ErrDenied) {
		t.Fatal("offered assignment", err)
	}
	seen := 0
	for _, b := range snapshot.Bindings {
		if b.RoleID != r.ID {
			continue
		}
		seen++
		if b.MemberID != seat.Member.ID || b.Revoked || len(b.Scopes) != 1 || b.Scopes[0] != domain.Whole {
			t.Fatal("bad root binding")
		}
		if err := s.Withdraw(east, withdraw(b)); !errors.Is(err, app.ErrDenied) {
			t.Fatal("withdrew root", err)
		}
	}
	if seen != 1 {
		t.Fatal("root binding count", seen)
	}
	if err := s.ChangePassword(east, api.PasswordChange{Current: testSecret, Next: testSecret + "-again"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Me(root); !errors.Is(err, app.ErrSession) {
		t.Fatal("other space session survived", err)
	}
}

func TestInstallationRootCatalogEvolution(t *testing.T) {
	ctx := t.Context()
	h := rolesFixture(t)
	if err := h.s.InstallRoot(ctx, testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, h.s, "east", "root", testSecret)
	old := h.builtin(t, "installation_root")
	def, err := module.Parse(notes.Bundle.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	def.Permissions = append(def.Permissions, api.Permission{ID: "notes.new_danger", Label: "新增高危点", Version: 1, Risk: "high", Scope: "object", Policy: "ordinary", Duties: []string{"developer"}})
	bundles := slices.Clone(h.bundles)
	bundles[2].Manifest, err = json.Marshal(def)
	if err != nil {
		t.Fatal(err)
	}
	next, err := app.New(h.bus, bundles)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := next.Prepare(ctx); err != nil {
			t.Fatal(err)
		}
	}
	auth, err := next.Authorization(root)
	if err != nil || !offered(t, auth, "notes.new_danger").Assignable {
		t.Fatal("missing new authority", err)
	}
	ordinary, err := next.Authorization(h.admin)
	if err != nil || offered(t, ordinary, "notes.new_danger").Assignable {
		t.Fatal("legacy admin silently expanded", err)
	}
	for _, r := range auth.Roles {
		if r.ID == old.ID && (r.Revision != old.Revision+1 || !slices.Contains(r.Permissions, "notes.new_danger")) {
			t.Fatal("root catalog refresh")
		}
		if r.ID != old.ID && slices.Contains(r.Permissions, "notes.new_danger") {
			t.Fatal("existing role changed")
		}
	}
	h.toggle(t, false)
	disabled, err := next.Authorization(root)
	if err != nil || offered(t, disabled, "notes.new_danger").Assignable {
		t.Fatal("disabled module exposed", err)
	}
}

func TestInstallationRootPackage(t *testing.T) {
	clearRootEnv(t)
	ctx := t.Context()
	base := t.TempDir()
	c := config.Config{Data: filepath.Join(base, "data"), KeyFile: filepath.Join(base, "key")}
	if err := config.Keygen(c.KeyFile); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MATRESTRA_ROOT_PASSWORD", testSecret)
	if err := InstallRoot(ctx, c, io.Discard); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bus := work.New(db)
	s, err := app.New(bus, installed())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := lifecycle.New(ctx, bus, installed(), s.Authorize); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, s, "default", "root", testSecret)
	auth, err := s.Authorization(root)
	if err != nil || len(auth.Limits) != len(auth.Permissions) || len(auth.Bindings) != 1 {
		t.Fatal("package initialization", err)
	}
	for _, p := range auth.Permissions {
		if p.Delegation != "current" || p.Version != p.LimitVersion {
			t.Fatal("missing delegation", p.ID)
		}
	}
}
