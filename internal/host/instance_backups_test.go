package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

func backupFixture(t *testing.T) (*instanceBackups, context.Context, context.Context) {
	t.Helper()
	h, s, admin := withOwner(t)
	if err := s.InstallRoot(t.Context(), testSecret, true); err != nil {
		t.Fatal(err)
	}
	root := mustLogin(t, s, "east", "root", testSecret)
	var schemas []store.Schema
	for _, bundle := range h.bundles {
		def, err := module.Parse(bundle.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		schemas = append(schemas, store.Schema{Definition: def, Files: bundle.Migrations})
	}
	b := &instanceBackups{accounts: s, bus: h.bus, data: &store.InstanceBackups{DB: h.db, Schemas: schemas}, key: func() ([]byte, error) { return bytes.Clone(h.key), nil }}
	return b, root, admin
}

func TestInstanceBackupsRootAndTicket(t *testing.T) {
	b, root, admin := backupFixture(t)
	proof := api.Proof{Password: testSecret}
	cmd := api.InstanceBackupReview{Operation: "create", Proof: proof}
	sample := api.InstanceBackupRef{ID: store.NewBackupID()}
	if _, err := b.list(admin); !errors.Is(err, access.ErrDenied) {
		t.Fatal("space administrator listed", err)
	}
	if _, err := b.verify(admin, sample); !errors.Is(err, access.ErrDenied) {
		t.Fatal("space administrator verified", err)
	}
	if _, err := b.review(admin, cmd); !errors.Is(err, access.ErrDenied) {
		t.Fatal("space administrator reviewed", err)
	}
	if _, err := b.create(root, api.InstanceBackupCreate{}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unreviewed", err)
	}
	if _, err := b.review(root, api.InstanceBackupReview{Operation: "restore", Proof: proof}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("online restore", err)
	}
	if _, err := b.verify(root, api.InstanceBackupRef{ID: "../data"}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("path accepted", err)
	}
	bad := cmd
	bad.Proof.Password += "wrong"
	if _, err := b.review(root, bad); err == nil {
		t.Fatal("incorrect proof")
	}
	ticket, err := b.review(root, cmd)
	if err != nil {
		t.Fatal(err)
	}
	create := api.InstanceBackupCreate{Ticket: ticket.Token}
	if _, err := b.create(admin, create); !errors.Is(err, access.ErrDenied) {
		t.Fatal("borrowed ticket", err)
	}
	b.busy.Store(true)
	if _, err := b.create(root, create); !errors.Is(err, store.ErrBusy) {
		t.Fatal("busy", err)
	}
	b.busy.Store(false)
	item, err := b.create(root, create)
	if err != nil || item.Bytes == 0 || item.Files != 2 || !store.ValidBackupID(item.ID) {
		t.Fatal("create", item, err)
	}
	if _, err := b.create(root, create); !errors.Is(err, access.ErrDenied) {
		t.Fatal("replay", err)
	}
	if got, err := b.verify(root, api.InstanceBackupRef{ID: item.ID}); err != nil || got != item {
		t.Fatal("verify", got, err)
	}
	west, err := b.accounts.CreateSpace(root, api.CreateSpace{Slug: "west", Name: "西侧"})
	if err != nil {
		t.Fatal(err)
	}
	ticket, err = b.review(root, cmd)
	if err != nil {
		t.Fatal(err)
	}
	token, err := b.accounts.Switch(root, api.SwitchSpace{ID: west.ID})
	if err != nil {
		t.Fatal(err)
	}
	switched := app.WithSession(t.Context(), token)
	if _, err := b.list(root); !errors.Is(err, access.ErrSession) {
		t.Fatal("previous session", err)
	}
	if _, err := b.create(switched, api.InstanceBackupCreate{Ticket: ticket.Token}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("ticket after switch", err)
	}
	if got, err := b.list(switched); err != nil || len(got.Items) != 1 || got.Items[0] != item {
		t.Fatal("installation view", got, err)
	}
}

func TestInstanceBackupDownload(t *testing.T) {
	b, root, admin := backupFixture(t)
	r := router(func() bool { return true })
	b.mount(r.With(iamhttp.Protect(b.accounts)))
	send := func(ctx context.Context, path string, in any, want int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(data))
		req.RemoteAddr = "127.0.0.1:7001"
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("%s returned %d, expected %d", path, w.Code, want)
		}
		if bytes.Contains(w.Body.Bytes(), []byte(testSecret)) {
			t.Fatal("credential reflected")
		}
		return w
	}
	review := func(operation, id string) string {
		t.Helper()
		res := send(root, api.Path("instanceBackupReview"), api.InstanceBackupReview{Operation: operation, ID: id, Proof: api.Proof{Password: testSecret}}, 200)
		var ticket api.Ticket
		if json.Unmarshal(res.Body.Bytes(), &ticket) != nil || ticket.Token == "" {
			t.Fatal("ticket")
		}
		return ticket.Token
	}
	dl := api.Path("instanceBackupDownload")
	id := store.NewBackupID()
	send(root, dl+"?ticket=value", api.InstanceBackupDownload{ID: id}, 400)
	send(root, dl, map[string]string{"id": id, "path": "../state"}, 400)
	send(root, dl, api.InstanceBackupDownload{ID: id}, 403)
	send(root, "/api/v1/instance/backups/restore", api.InstanceBackupRef{ID: id}, 404)
	create := review("create", "")
	send(root, dl, api.InstanceBackupDownload{ID: id, Ticket: create}, 403)
	res := send(root, api.Path("instanceBackupCreate"), api.InstanceBackupCreate{Ticket: create}, 200)
	var item api.InstanceBackup
	if json.Unmarshal(res.Body.Bytes(), &item) != nil || item.ID == "" {
		t.Fatal("backup")
	}
	download := api.InstanceBackupDownload{ID: item.ID, Ticket: review("download", item.ID)}
	send(admin, dl, download, 403)
	send(root, dl, api.InstanceBackupDownload{ID: id, Ticket: download.Ticket}, 409)
	res = send(root, dl, download, 200)
	if res.Header().Get("Content-Type") != "application/gzip" || !strings.Contains(res.Header().Get("Content-Disposition"), item.ID+".tar.gz") || !bytes.HasPrefix(res.Body.Bytes(), []byte{31, 139}) {
		t.Fatal("invalid archive response")
	}
	send(root, dl, download, 403)
	// The session can disappear during export. Do not release a single byte.
	download.Ticket = review("download", item.ID)
	old := b.key
	var captured []byte
	b.key = func() ([]byte, error) {
		if err := b.accounts.Logout(root); err != nil {
			return nil, err
		}
		captured, _ = old()
		return captured, nil
	}
	res = send(root, dl, download, 401)
	if !bytes.Equal(captured, make([]byte, 32)) || res.Header().Get("Content-Disposition") != "" {
		t.Fatal("key or response retained")
	}
	for _, outcome := range []string{"ok", "failed"} {
		var n int
		if err := b.bus.DB.Read().QueryRow("SELECT COUNT(*) FROM audit_records WHERE target=? AND action='instance.backup.download' AND outcome=?", item.ID, outcome).Scan(&n); err != nil || n != 1 {
			t.Fatal("download audit", outcome, n, err)
		}
	}
}
