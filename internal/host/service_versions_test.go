package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestServiceVersionInspect(t *testing.T) {
	h := newTransfers(t, "test")
	in := api.ServiceVersionTarget{ProjectID: h.target.ProjectID, TargetID: h.target.ID, Revision: h.target.Revision}
	inspect := func(want string) api.ServiceVersionResult {
		t.Helper()
		row, err := h.svc.ServiceVersionCheck(h.actor, in)
		if err != nil || row.State != want || row.CheckedAt == 0 {
			t.Fatal(want, row, err)
		}
		return row
	}
	h.state.Platform = "untrusted remote text"
	if row, err := h.svc.ServiceVersionCheck(h.actor, in); !errors.Is(err, access.ErrConflict) || row.Platform != "" {
		t.Fatal("untrusted platform", row, err)
	}
	h.state.Platform = "linux/amd64"
	inspect("empty")
	ref := h.enqueue(t)
	if _, err := h.svc.ServiceVersionCheck(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("active deployment", err)
	}
	h.worker.Cycle(t.Context())
	result := inspect("match")
	if result.Expected == nil || result.Expected.Slot != ref.ID || result.Actual == nil || *result.Actual != h.state || result.ArtifactID != h.file.ID || !result.Healthy {
		t.Fatal("active version", result)
	}
	alias := h.target.DeployConfig
	alias.ID, alias.Revision = "", 0
	alias.Name = "同目录其他实例"
	other, err := h.svc.ApplyTarget(h.actor, api.TargetApply{Config: alias})
	if err != nil {
		t.Fatal(err)
	}
	in.TargetID = other.ID
	if row := inspect("untracked"); row.Expected != nil || row.Actual != nil || row.ArtifactID != "" {
		t.Fatal("alias exposed release", row)
	}
	in.TargetID = h.target.ID
	h.state.Digest = "unrecognized"
	if row := inspect("different"); row.Actual != nil {
		t.Fatal("raw untrusted digest", row)
	}
	h.state = api.DeployBaseline{Platform: "linux/amd64"}
	inspect("missing")
	h.svc.Transfer = func(session sshexec.Session, request relay.Transfer) (relay.Receipt, error) {
		if request.Action != "inspect" || request.Content != nil || request.Variables != nil {
			t.Fatal("not read-only", request.Action)
		}
		h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
		return h.remote(session, request)
	}
	if row, err := h.svc.ServiceVersionCheck(h.actor, in); !errors.Is(err, access.ErrDenied) || row.State != "" {
		t.Fatal("revoked mid-check", err, row)
	}
	if h.sends != 1 || h.switches != 1 {
		t.Fatal("inspection issued writes")
	}
}
func TestServiceVersionCheckRejectsStaleProductionRequest(t *testing.T) {
	h := newTransfers(t, "production")
	h.svc.Transfer = func(sshexec.Session, relay.Transfer) (relay.Receipt, error) {
		t.Fatal("unexpected SSH operation")
		return relay.Receipt{}, nil
	}
	in := api.ServiceVersionTarget{ProjectID: h.target.ProjectID, TargetID: h.target.ID, Revision: h.target.Revision}
	if _, err := h.svc.ServiceVersionCheck(h.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing production grant", err)
	}
	in.Revision++
	if _, err := h.svc.ServiceVersionCheck(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
}
