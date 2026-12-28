package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"golang.org/x/crypto/ssh"
)

type protectionVault struct{ valid bool }

func (v *protectionVault) Resolve(_ context.Context, _ *sql.Tx, a access.Subject, id string, in api.VaultUse) (api.VaultUse, error) {
	if !v.valid || id != "database" || in.Purpose != "delivery" || in.Kind != "job" || in.Target != "pg.remote.source" || in.Version != 3 {
		return in, access.ErrDenied
	}
	in.ReferenceID = a.Member + "-source"
	return in, nil
}
func (v *protectionVault) WithConsumer(context.Context, access.Subject, string, api.VaultUse, func(context.Context, *sql.Tx) error, func([]byte) error) error {
	return access.ErrDenied
}

func TestProjectProtection(t *testing.T) {
	h := newTransfers(t, "test", "delivery.protect")
	s := h.svc
	vault := &protectionVault{true}
	s.Vault = vault
	machine := h.target.Machine
	key := api.ProtectionQuery{ProjectID: machine.ProjectID, Service: "db"}
	_, err := s.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{ProjectID: key.ProjectID, Service: "db", Name: "DB"}})
	if err != nil {
		t.Fatal(err)
	}
	source := api.ProtectionDatabase{Machine: machine, Port: 5432, Database: "orders", User: "backup", CredentialID: "database", Version: 3}
	in := api.ProtectionConfig{ProjectID: key.ProjectID, Service: key.Service, Storage: machine, Source: source, Directory: "/srv/backup", RetentionDays: 7, TimeZone: "UTC", Cron: "* * * * *"}
	if _, err = s.ProtectionSave(h.actor, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("same server", err)
	}
	in.Storage.Target = "backup"
	if _, err = s.ProtectionSave(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("same SSH identity", err)
	}
	freeze := s.Freeze
	s.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		value, err := freeze(ctx, tx, a, id)
		value.Binding.Trusted.Fingerprint = "pin-" + id
		return value, err
	}
	saved, err := s.ProtectionSave(h.actor, in)
	if err != nil || saved.Revision != 1 {
		t.Fatal("save", err)
	}
	if _, err = s.ProtectionSave(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	_, reader, _ := h.operator(t, "backupviewer", "projects.read", "delivery.read", "delivery.artifacts")
	if _, err = s.ProtectionPage(reader, key); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read without protection grant", err)
	}
	page, err := s.ProtectionPage(h.actor, key)
	if err != nil || page.Config == nil || page.NextAt <= h.now.UnixMilli() {
		t.Fatal("page", err)
	}
	inJob := api.ProtectionCommand{ProjectID: key.ProjectID, Service: "db", Revision: 1, Kind: "backup", RequestID: "79f24e20-8546-4222-ab29-911b9aa3c348"}
	job, err := s.ProtectionStart(h.actor, inJob)
	if err != nil || job.Status != "queued" {
		t.Fatal("queue", err)
	}
	if _, err = s.ProtectionSave(h.actor, saved); !errors.Is(err, access.ErrConflict) {
		t.Fatal("write while busy", err)
	}
	if _, err = s.ProtectionStart(h.actor, inJob); !errors.Is(err, access.ErrConflict) {
		t.Fatal("duplicate", err)
	}
	connects := 0
	s.Connect = func(context.Context, access.Subject, remote.Target, func(context.Context, *sql.Tx) error, func(*ssh.Client) error) error {
		connects++
		return errors.New("credential-should-never-be-returned")
	}
	vault.valid = false
	cycle := func() {
		j, err := h.bus.Claim(h.actor, "worker", time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		handler := h.worker.Handlers[work.Route{Module: j.Module, Name: j.Kind}]
		result, err := handler(h.actor, j)
		if err != nil {
			t.Fatal("execute", err)
		}
		if err = h.bus.Finish(h.actor, j, result); err != nil {
			t.Fatal("commit", err)
		}
	}
	cycle()
	page, err = s.ProtectionPage(h.actor, key)
	if err != nil || len(page.Jobs) != 1 || page.Jobs[0].Reason != "stale" || connects != 0 {
		t.Fatal("revoked", err, page.Jobs, connects)
	}
	vault.valid = true
	if _, err = s.ProtectionStart(h.actor, inJob); !errors.Is(err, access.ErrConflict) {
		t.Fatal("request replay", err)
	}
	tick := func() {
		h.now = h.now.Add(2 * time.Minute)
		command, err := h.worker.Handlers[work.Route{Module: "delivery", Name: "protect_tick"}](h.actor, work.Job{})
		if err != nil {
			t.Fatal(err)
		}
		if err = h.db.Write(h.actor, command); err != nil {
			t.Fatal(err)
		}
	}
	tick()
	cycle()
	page, err = s.ProtectionPage(h.actor, key)
	if err != nil || len(page.Jobs) != 2 || page.Jobs[0].Trigger != "schedule" || page.Jobs[0].Reason != "connection" || connects != 1 || len(page.Copies) != 0 {
		t.Fatal("scheduled job did not record sanitized failure", err, page.Jobs)
	}
	vault.valid = false
	tick()
	page, err = s.ProtectionPage(h.actor, key)
	if err != nil || len(page.Jobs) != 2 || !page.Stale || page.NextAt != 0 {
		t.Fatal("stale schedule", err, page.Stale, page.NextAt)
	}
	vault.valid = true
	saved.Cron = ""
	saved, err = s.ProtectionSave(h.actor, saved)
	if err != nil {
		t.Fatal(err)
	}
	// A prior storage binding must still match today. Seed old recovery
	// points independently of the simulated network failure above.
	storage, err := s.Freeze(h.actor, nil, access.Subject{}, in.Storage.Target)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(h.actor, func(ctx context.Context, tx *sql.Tx) error {
		for i, id := range []string{"old", "verified", "pinned", "newest"} {
			at := h.now.AddDate(0, 0, -20+i).UnixMilli()
			check := int64(0)
			if id == "verified" {
				check = at + 1
			}
			raw, err := json.Marshal(map[string]any{
				"Copy":    api.ProtectionCopy{ID: id, CreatedAt: at, Path: "/srv/backup/mx-" + id + ".dump"},
				"Storage": in.Storage, "Binding": storage.Binding,
			})
			if err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, `INSERT INTO delivery_protection_copies(space_id,project_id,service,id,created_at,snapshot,status,verified_at) VALUES(?,?,?,?,?,?,'available',?)`, h.space, key.ProjectID, key.Service, id, at, raw, check); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	pin := api.ProtectionPin{ProjectID: key.ProjectID, Service: key.Service, CopyID: "pinned", Pinned: true}
	if out, err := s.ProtectionPin(h.actor, pin); err != nil || !out.Pinned || out.Removable {
		t.Fatal("pin", out, err)
	}
	page, err = s.ProtectionPage(h.actor, key)
	if err != nil || len(page.Copies) != 4 {
		t.Fatal("copies", err)
	}
	inJob.Kind, inJob.Revision, inJob.RequestID = "cleanup", saved.Revision, "73d8f112-61d5-4099-97f2-20f059e3c934"
	for _, point := range page.Copies {
		if point.Removable != (point.ID == "old") {
			t.Fatal("wrong retention policy", point)
		}
		if !point.Removable {
			inJob.CopyID = point.ID
			if _, err = s.ProtectionStart(h.actor, inJob); !errors.Is(err, access.ErrConflict) {
				t.Fatal("unprotected", point.ID, err)
			}
		}
	}
	inJob.CopyID = "old"
	if _, err = s.ProtectionStart(h.actor, inJob); err != nil {
		t.Fatal(err)
	}
	pin.CopyID = "old"
	if _, err = s.ProtectionPin(h.actor, pin); !errors.Is(err, access.ErrConflict) {
		t.Fatal("pinned after deletion started", err)
	}
	cycle()
}
