package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func maintenanceWork(t *testing.T, h *transferLab, actor context.Context, selected map[string]api.SSHBinding, start, end int64) []api.SSHMaintenanceWork {
	t.Helper()
	var result []api.SSHMaintenanceWork
	err := h.svc.Run(actor, "ssh.maintenance_impact", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		result, err = h.svc.MaintenanceDelivery(ctx, tx, a, selected, start, end)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"credential-", "orders_private", "/srv/", "SHA256:", "private_database", "secret-user"} {
		if strings.Contains(string(raw), marker) {
			t.Fatal("machine or database detail in read projection")
		}
	}
	return result
}

func TestSSHMaintenanceReleases(t *testing.T) {
	h := newTransfers(t, "test")
	s := h.svc
	_, reader, _ := h.operator(t, "releaseviewer", "projects.read", "delivery.read", "delivery.artifacts")
	_, denied, _ := h.operator(t, "noviewer", "projects.read", "delivery.read")
	machine, err := s.Freeze(h.actor, nil, access.Subject{}, "remote")
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]api.SSHBinding{"remote": machine.Binding}
	check := func(ctx context.Context, status string) {
		t.Helper()
		got := maintenanceWork(t, h, ctx, selected, 0, 0)
		if status == "" && len(got) != 0 || status != "" && (len(got) != 1 || got[0].Status != status ||
			got[0].ProjectID != h.file.ProjectID || got[0].Service != "app" || got[0].Role != "target" || got[0].Kind != "deploy") {
			t.Fatalf("want %q, got %+v", status, got)
		}
	}
	check(reader, "")
	ref := h.enqueue(t)
	check(reader, "queued")
	check(denied, "")
	if h.sends != 0 || h.switches != 0 {
		t.Fatal("maintenance attempted remote work")
	}
	h.worker.Cycle(t.Context())
	s.Connect, s.Freeze, s.Vault = nil, nil, nil
	check(reader, "active")
	rebound := machine.Binding
	rebound.Trusted.Fingerprint = "another-machine"
	selected["remote"] = rebound
	check(reader, "")
	selected["remote"] = machine.Binding
	use := s.Use
	s.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	check(reader, "")
	s.Use = nil
	check(reader, "")
	s.Use = use
	// Keep the global physical release intact but remove the local receipt.
	err = h.db.Write(h.actor, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delivery_deployments SET space_id='elsewhere' WHERE space_id=? AND id=?", h.space, ref.ID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	check(reader, "")
}

func maintenanceProtection(t *testing.T, verify bool) (*transferLab, api.ProtectionConfig, map[string]api.SSHBinding) {
	t.Helper()
	h := newTransfers(t, "test", "delivery.protect")
	s := h.svc
	s.Vault = &maintenanceVault{protectionVault{true}}
	machine := h.target.Machine
	_, err := s.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{ProjectID: machine.ProjectID, Service: "db", Name: "DB"}})
	if err != nil {
		t.Fatal(err)
	}
	selected := map[string]api.SSHBinding{}
	freeze := s.Freeze
	s.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		r, err := freeze(ctx, tx, a, id)
		r.Binding.Trusted.Fingerprint = "pin-" + id
		selected[id] = r.Binding
		return r, err
	}
	c := api.ProtectionConfig{ProjectID: machine.ProjectID, Service: "db", Storage: machine, Directory: "/srv/private_database",
		Source:        api.ProtectionDatabase{Machine: machine, Database: "orders_private", User: "secret-user", CredentialID: "database", Version: 3, Port: 5432},
		RetentionDays: 7, TimeZone: "UTC", Cron: "* * * * *"}
	c.Storage.Target = "backup"
	if verify {
		db := c.Source
		db.Machine.Target, db.CredentialID = "restorer", "restore"
		c.Verify = &db
	}
	if _, err = s.ProtectionSave(h.actor, c); err != nil {
		t.Fatal(err)
	}
	return h, c, selected
}

func TestSSHMaintenanceBackups(t *testing.T) {
	h, c, selected := maintenanceProtection(t, false)
	s := h.svc
	_, reader, _ := h.operator(t, "backupdenied", "projects.read", "delivery.read", "delivery.artifacts")
	start := h.now.Truncate(time.Minute).Add(4 * time.Minute).UnixMilli()
	end := start + time.Minute.Milliseconds()
	got := maintenanceWork(t, h, h.actor, selected, start, end)
	if len(got) != 2 || got[0].Role != "source" || got[1].Role != "storage" || got[0].At >= start ||
		got[0].WindowAt != start || got[1].WindowAt != start || got[0].Status != "scheduled" {
		t.Fatalf("first backup inside window %+v", got)
	}
	got = maintenanceWork(t, h, h.actor, selected, start+1, end)
	if len(got) != 2 || got[0].WindowAt != 0 || got[1].WindowAt != 0 {
		t.Fatal("window end must be exclusive", got)
	}
	job, err := s.ProtectionStart(h.actor, api.ProtectionCommand{ProjectID: c.ProjectID, Service: c.Service,
		Kind: "backup", Revision: 1, RequestID: "ecdc428a-bd4d-4c90-8ca9-ad81ee945740"})
	if err != nil {
		t.Fatal(err)
	}
	s.Connect, s.Freeze, s.Vault = nil, nil, nil
	if got := maintenanceWork(t, h, reader, selected, start, end); len(got) != 0 {
		t.Fatal("backup without permission", got)
	}
	got = maintenanceWork(t, h, h.actor, selected, start, end)
	if len(got) != 4 || got[2].Status != "queued" || got[2].ID != job.ID || got[3].Role != "storage" || got[3].WindowAt != 0 {
		t.Fatal("queued backup", got)
	}
	rebound := selected["remote"]
	rebound.Revision++
	selected["remote"] = rebound
	got = maintenanceWork(t, h, h.actor, selected, start, end)
	if len(got) != 2 || got[0].ServerID != "backup" || got[1].ServerID != "backup" {
		t.Fatal("old source binding exposed", got)
	}
	s.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrConflict }
	if got := maintenanceWork(t, h, h.actor, selected, start, end); len(got) != 0 {
		t.Fatal("stale project reference", got)
	}
}

type maintenanceVault struct{ protectionVault }

func (v *maintenanceVault) Resolve(ctx context.Context, tx *sql.Tx, a access.Subject, id string, in api.VaultUse) (api.VaultUse, error) {
	if id == "restore" && in.Target == "pg.restorer.verify" {
		in.ReferenceID = a.Member + "-restore"
		return in, nil
	}
	return v.protectionVault.Resolve(ctx, tx, a, id, in)
}

func TestSSHMaintenanceVerifyCopy(t *testing.T) {
	h, c, selected := maintenanceProtection(t, true)
	s := h.svc
	original := c.Storage
	original.Target = "original"
	target, err := s.Freeze(h.actor, nil, access.Subject{}, original.Target)
	if err != nil {
		t.Fatal(err)
	}
	err = h.db.Write(h.actor, func(ctx context.Context, tx *sql.Tx) error {
		snapshot, err := json.Marshal(map[string]any{"Copy": api.ProtectionCopy{ID: "old", Path: "/srv/private_database"},
			"Storage": original, "Binding": target.Binding})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_protection_copies(space_id,project_id,service,id,created_at,snapshot,status)
 VALUES(?,?,?,'old',?,?,'available')`, h.space, c.ProjectID, c.Service, h.now.UnixMilli(), snapshot)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ProtectionStart(h.actor, api.ProtectionCommand{ProjectID: c.ProjectID, Service: c.Service,
		Kind: "verify", CopyID: "old", Revision: 1, RequestID: "73360604-5c90-4a99-b363-134bb3398380"}); err != nil {
		t.Fatal(err)
	}
	delete(selected, "remote")
	got := maintenanceWork(t, h, h.actor, selected, h.now.UnixMilli(), h.now.Add(time.Hour).UnixMilli())
	if len(got) != 4 || got[0].ServerID != "backup" || got[0].WindowAt == 0 || got[1].Role != "verify" ||
		got[1].WindowAt != 0 || got[2].Kind != "verify" || got[2].ServerID != "original" ||
		got[3].ServerID != "restorer" || got[3].Status != "queued" {
		t.Fatal("verification must use historical storage, not the next backup destination", got)
	}
}

func TestSSHMaintenanceWithoutDelivery(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	lab := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect")
	lab.observe(t, pin)
	lab.applySSH(t, api.SSHChange{Action: "trust", Identity: lab.binding.Observed})
	lab.svc.MaintenanceDelivery = func(context.Context, *sql.Tx, access.Subject, map[string]api.SSHBinding, int64, int64) ([]api.SSHMaintenanceWork, error) {
		return nil, errors.New("delivery is not installed")
	}
	req := api.SSHInspectionRequest{Action: "maintenance", Targets: []api.SSHInspectionTarget{{Target: lab.binding.SSHRef}}}
	if result, err := lab.svc.MaintenanceImpact(lab.actor, req); err != nil || len(result.Delivery) != 0 {
		t.Fatal("uninstalled optional module", err)
	}
}
