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
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

func pinnedVersions(targets ...api.DeployTarget) api.ServiceVersionBatch {
	first := targets[0]
	b := api.ServiceVersionBatch{VersionScope: api.VersionScope{ProjectID: first.ProjectID, Service: first.Service, Environment: first.Machine.Environment}}
	for _, t := range targets {
		b.Targets = append(b.Targets, api.VersionSelection{TargetID: t.ID, ServerID: t.Machine.Target, Revision: t.Revision})
	}
	return b
}

func TestServiceVersionReports(t *testing.T) {
	h := newTransfers(t, "test")
	activated := h.enqueue(t)
	h.worker.Cycle(t.Context())
	in := pinnedVersions(h.target)
	q := api.VersionReportQuery{VersionScope: in.VersionScope}
	first, err := h.svc.ServiceVersionCheckBatch(h.actor, in)
	if err != nil || len(first.Rows) != 1 || first.Counts.Match != 1 || first.Rows[0].File.Actual == nil || first.Rows[0].File.Actual.Slot != activated.ID || !first.CanRemove {
		t.Fatal(first, err)
	}
	_, reader, binding := h.operator(t, "versionreader", "projects.read", "delivery.read", "delivery.artifacts")
	if _, err := h.svc.ServiceVersionCheckBatch(reader, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only inspection", err)
	}
	calls := 0
	h.svc.Transfer = func(_ sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		calls++
		if r.Action != "inspect" || r.Content != nil || len(r.Variables) != 0 {
			t.Error("unexpected mutation")
		}
		return relay.Receipt{}, errors.New("remote text must never be stored")
	}
	h.now = h.now.Add(time.Second)
	failed, err := h.svc.ServiceVersionCheckBatch(h.actor, in)
	if err != nil || failed.Counts.Unreachable != 1 || len(failed.Rows) != 1 {
		t.Fatal(failed, err)
	}
	row := failed.Rows[0]
	if row.File.Expected == nil || row.File.Expected.Slot != activated.ID || row.File.Actual != nil || row.Previous == nil || row.Previous.Actual.Slot != activated.ID || row.Previous.CheckedAt != first.Rows[0].File.CheckedAt {
		t.Fatal("failed read presented as observed", row)
	}
	raw, _ := json.Marshal(failed)
	for _, private := range []string{"SHA256:", "credential-", "remote text", "/srv/"} {
		if strings.Contains(string(raw), private) {
			t.Fatal("private field", private)
		}
	}
	if p, err := h.svc.ServiceVersionReports(reader, q); err != nil || len(p.Items) != 2 || p.Items[0].ID != failed.ID || p.Items[1].Counts.Stale != 1 {
		t.Fatal("history", p, err)
	}
	if item, err := h.svc.ServiceVersionReport(reader, first.VersionReportRef); err != nil || item.CanRemove || item.Rows[0].File.State != "match" || item.Rows[0].State != "stale" {
		t.Fatal("stale historic reading", item, err)
	}
	invalid := first.VersionReportRef
	invalid.Environment = "another"
	if v, err := h.svc.ServiceVersionReport(reader, invalid); err == nil || len(v.Rows) != 0 {
		t.Fatal("other environment", v, err)
	}
	if _, err := h.svc.ServiceVersionReportRemove(reader, first.VersionReportRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("removed by reader", err)
	}
	if _, err := h.svc.ServiceVersionReportRemove(h.actor, first.VersionReportRef); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ServiceVersionReport(reader, first.VersionReportRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("soft deleted report", err)
	}
	if v, err := h.svc.ServiceVersionReport(reader, failed.VersionReportRef); err != nil || v.Rows[0].Previous != nil {
		t.Fatal("deleted observation retained", v, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(binding)); err != nil {
		t.Fatal(err)
	}
	if p, err := h.svc.ServiceVersionReports(reader, q); !errors.Is(err, access.ErrDenied) || len(p.Items) != 0 {
		t.Fatal("reader revoked", p, err)
	}
	c := h.target.DeployConfig
	c.Remove = true
	proof, err := h.svc.ReviewTarget(h.actor, api.TargetReview{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c, Token: proof.Token}); err != nil {
		t.Fatal(err)
	}
	if p, err := h.svc.ServiceVersionReports(h.actor, q); err != nil || len(p.Items) != 0 {
		t.Fatal("detached target in history", p, err)
	}
	if _, err := h.svc.ServiceVersionReport(h.actor, failed.VersionReportRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("detached target detail", err)
	}
	if calls != 1 || h.sends != 1 || h.switches != 1 {
		t.Fatal("history made remote requests", calls, h.sends, h.switches)
	}
}

func TestServiceVersionBatchMixedAndRevocation(t *testing.T) {
	h := newTransfers(t, "test")
	one := h.target
	h.enqueue(t)
	h.worker.Cycle(t.Context())
	firstState := h.state
	secondHost := h.svc.Hosts[0]
	secondHost.Root = "/srv/alternate"
	secondHost.Fingerprint = "SHA256:" + strings.Repeat("B", 43)
	h.svc.Hosts = append(h.svc.Hosts, secondHost)
	original := h.svc.Freeze
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := original(ctx, tx, a, id)
		if id == "second" {
			v.Binding.Trusted.Fingerprint = secondHost.Fingerprint
		}
		return v, err
	}
	c := one.DeployConfig
	c.ID, c.Revision, c.Name, c.Machine.Reference, c.Machine.Target = "", 0, "第二台", "other", "second"
	var err error
	h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	h.state = api.DeployBaseline{Platform: "linux/amd64"}
	h.file = h.seedArtifactData(t, h.space, 0, []byte("second version"))
	h.enqueue(t)
	h.worker.Cycle(t.Context())
	in := pinnedVersions(one, h.target)
	h.svc.Transfer = func(_ sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		actual := firstState
		if r.Root == secondHost.Root {
			actual = h.state
		}
		return relay.Receipt{State: "observed", Actual: actual}, nil
	}
	v, err := h.svc.ServiceVersionCheckBatch(h.actor, in)
	if err != nil || len(v.Rows) != 2 || v.Counts.Match != 2 || !v.Mixed {
		t.Fatal("mixed content", v, err)
	}
	ref := v.VersionReportRef
	ref.TargetID = one.ID
	page, err := h.svc.ServiceVersionReports(h.actor, api.VersionReportQuery{VersionScope: in.VersionScope, TargetID: one.ID})
	if err != nil || len(page.Items) != 1 || page.Items[0].Mixed || page.Items[0].Counts.Match != 1 || page.Items[0].VersionReportRef != ref {
		t.Fatal("target-scoped summary leaked other machine", page, err)
	}
	if single, err := h.svc.ServiceVersionReport(h.actor, ref); err != nil || len(single.Rows) != 1 || single.Rows[0].TargetID != one.ID || single.CanRemove || single.Mixed {
		t.Fatal("target-scoped report", single, err)
	}
	if _, err := h.svc.ServiceVersionReportRemove(h.actor, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("removed from narrowed report", err)
	}
	ref.TargetID = "unknown"
	if hidden, err := h.svc.ServiceVersionReport(h.actor, ref); !errors.Is(err, access.ErrDenied) || len(hidden.Rows) > 0 {
		t.Fatal("unknown target", hidden, err)
	}
	h.svc.Use = func(_ context.Context, _ *sql.Tx, _ access.Subject, use api.ProjectUse) error {
		if use.Target == "second" {
			return access.ErrDenied
		}
		return nil
	}
	filtered, err := h.svc.ServiceVersionReport(h.actor, v.VersionReportRef)
	if err != nil || len(filtered.Rows) != 1 || filtered.Mixed || filtered.Counts.Match != 1 || filtered.CanRemove || filtered.Rows[0].ServerID != one.Machine.Target {
		t.Fatal("revoked server leaked", filtered, err)
	}
	if _, err := h.svc.ServiceVersionReportRemove(h.actor, v.VersionReportRef); !errors.Is(err, access.ErrDenied) {
		t.Fatal("removed partly hidden report", err)
	}
}

func TestServiceVersionBatchActivationChanged(t *testing.T) {
	h := newTransfers(t, "test")
	before := h.enqueue(t)
	h.worker.Cycle(t.Context())
	old := h.state
	in := pinnedVersions(h.target)
	report, err := h.svc.ServiceVersionCheckBatch(h.actor, in)
	if err != nil || report.Counts.Match != 1 {
		t.Fatal(report, err)
	}
	h.now = h.now.Add(time.Second)
	h.file = h.seedArtifactData(t, h.space, 0, []byte("new release"))
	after := h.enqueue(t)
	h.worker.Cycle(t.Context())
	archive, err := h.svc.ServiceVersionReport(h.actor, report.VersionReportRef)
	if err != nil || archive.Counts.Stale != 1 || archive.Rows[0].File.State != "match" || archive.Rows[0].File.Actual.Slot != before.ID {
		t.Fatal("last activation did not invalidate history", archive, err)
	}
	h.state = old
	now, err := h.svc.ServiceVersionCheckBatch(h.actor, in)
	if err != nil || now.Counts.Different != 1 || now.Rows[0].File.Expected == nil || now.Rows[0].File.Actual == nil || now.Rows[0].File.Expected.Slot != after.ID || now.Rows[0].File.Actual.Slot != before.ID {
		t.Fatal("did not show expected and live release independently", now, err)
	}
}

func TestServiceVersionBatchPreflight(t *testing.T) {
	h := newTransfers(t, "test")
	in := pinnedVersions(h.target)
	calls := 0
	h.svc.Transfer = func(_ sshexec.Session, r relay.Transfer) (relay.Receipt, error) {
		calls++
		if _, err := h.svc.ServiceVersionCheckBatch(h.actor, in); !errors.Is(err, access.ErrConflict) {
			t.Error("duplicate running check", err)
		}
		h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
		return relay.Receipt{State: "observed", Actual: h.state}, nil
	}
	for _, change := range []func(*api.ServiceVersionBatch){
		func(b *api.ServiceVersionBatch) { b.Environment = "other" },
		func(b *api.ServiceVersionBatch) { b.Service = "other" },
		func(b *api.ServiceVersionBatch) { b.Targets = nil },
		func(b *api.ServiceVersionBatch) { b.Targets = append(b.Targets, b.Targets[0]) },
		func(b *api.ServiceVersionBatch) { b.Targets[0].Revision++ },
		func(b *api.ServiceVersionBatch) { b.Targets[0].ServerID = "alias" },
	} {
		bad := pinnedVersions(h.target)
		change(&bad)
		if _, err := h.svc.ServiceVersionCheckBatch(h.actor, bad); err == nil {
			t.Fatal("invalid selection accepted", bad)
		}
	}
	if calls != 0 {
		t.Fatal("read before validating entire selection", calls)
	}
	if v, err := h.svc.ServiceVersionCheckBatch(h.actor, in); !errors.Is(err, access.ErrDenied) || v.ID != "" || calls != 1 {
		t.Fatal("revoked during check", v, err, calls)
	}
	var n int
	if err := h.db.Read().QueryRowContext(t.Context(), "SELECT count(*) FROM delivery_version_reports").Scan(&n); err != nil || n != 0 {
		t.Fatal("persisted without final grant", n, err)
	}
}
