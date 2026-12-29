package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	relay "github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
)

func TestDeploymentHistoryVisiblePages(t *testing.T) {
	h := newTransfers(t, "test")
	first := h.enqueue(t)
	h.worker.Cycle(t.Context())

	// Keep the original activation, add a page of newer attempts on the
	// same server, then a full page on a different, inaccessible server.
	ids := []string{first.ID}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		for i := 1; i <= 102; i++ {
			id, machine := rand.Text(), h.target.Machine.Target
			if i > 51 {
				machine = "other"
			} else {
				ids = append(ids, id)
			}
			at := h.now.UnixMilli() + int64(i)
			if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_deployments(space_id,project_id,id,job,created_at,phase,status,snapshot)
 SELECT space_id,project_id,?1,?1,?2,phase,status,CAST(json_set(CAST(snapshot AS TEXT),
 '$.id',?1,'$.jobId',?1,'$.createdAt',?2,'$.target.machine.target',?3) AS BLOB)
 FROM delivery_deployments WHERE space_id=?4 AND id=?5`, id, at, machine, h.space, first.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, reader, _ := h.operator(t, "historyreader", "projects.read", "delivery.read", "delivery.artifacts")
	h.svc.Use = func(_ context.Context, _ *sql.Tx, _ access.Subject, machine api.ProjectUse) error {
		if machine == h.target.Machine {
			return nil
		}
		return access.ErrDenied
	}
	for _, query := range []api.DeploymentQuery{
		{ProjectID: h.target.ProjectID},
		{ProjectID: h.target.ProjectID, TargetID: h.target.ID, Revision: h.target.Revision},
	} {
		for _, off := range []int{0, 2, 50, 52} {
			query.Offset = off
			page, err := h.svc.Deployments(reader, query)
			if err != nil || len(page.Items) != min(50, len(ids)-off) || page.More != (len(ids)-off > 50) {
				t.Fatalf("visible offset %d: got %d receipts, more=%v, err=%v", off, len(page.Items), page.More, err)
			}
			for i, row := range page.Items {
				if row.ID != ids[len(ids)-1-off-i] || row.Target.Machine != h.target.Machine {
					t.Fatalf("wrong receipt at offset %d index %d", off, i)
				}
			}
		}
	}
	// The last 50 accessible receipts are followed only by denied rows.
	// Seeing 51 physical rows must not advertise another visible page.
	h.svc.Use = func(_ context.Context, _ *sql.Tx, _ access.Subject, machine api.ProjectUse) error {
		if machine.Target == "other" {
			return nil
		}
		return access.ErrDenied
	}
	tail, err := h.svc.Deployments(reader, api.DeploymentQuery{ProjectID: h.target.ProjectID, Offset: 1})
	if err != nil || tail.More || len(tail.Items) != 50 {
		t.Fatal("inaccessible tail advertised another page", len(tail.Items), tail.More, err)
	}
	if _, err := h.svc.Deployments(reader, api.DeploymentQuery{ProjectID: h.target.ProjectID, Offset: -1}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("negative offset", err)
	}
}

func TestDeploymentHistoryTracksCurrentInstance(t *testing.T) {
	h := newTransfers(t, "test")
	h.enqueue(t)
	h.worker.Cycle(t.Context())
	// A different target can share the exact machine and directory.
	// Its publication must not appear in the first target's history.
	original := h.target
	c := original.DeployConfig
	c.ID, c.Revision, c.Name = "", 0, "同目录别名"
	var err error
	h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil {
		t.Fatal(err)
	}
	second := h.enqueue(t)
	h.worker.Cycle(t.Context())
	_, reader, _ := h.operator(t, "inspecthistory", "projects.read", "delivery.read", "delivery.artifacts")
	_, limited, _ := h.operator(t, "noartifacts", "projects.read", "delivery.read")
	h.svc.Transfer = func(sshexec.Session, relay.Transfer) (relay.Receipt, error) {
		t.Fatal("history contacted the host")
		return relay.Receipt{}, nil
	}
	q := api.DeploymentQuery{ProjectID: original.ProjectID, TargetID: h.target.ID, Revision: h.target.Revision}
	read := func(wantID string) {
		t.Helper()
		page, err := h.svc.Deployments(reader, q)
		if err != nil || page.More || (wantID == "" && len(page.Items) != 0) {
			t.Fatal("unexpected target history", len(page.Items), page.More, err)
		}
		if wantID != "" && (len(page.Items) != 1 || page.Items[0].ID != wantID || page.Items[0].Reconcile != nil) {
			t.Fatal("wrong instance or inspection privileges in history")
		}
	}
	read(second.ID)
	for _, bad := range []api.DeploymentQuery{
		{ProjectID: q.ProjectID, TargetID: q.TargetID},
		{ProjectID: q.ProjectID, Revision: q.Revision},
		{ProjectID: q.ProjectID, TargetID: q.TargetID, Revision: -1},
	} {
		if page, err := h.svc.Deployments(reader, bad); !errors.Is(err, access.ErrInvalid) || len(page.Items) != 0 {
			t.Fatal("unpaired query", err)
		}
	}
	if page, err := h.svc.Deployments(limited, q); !errors.Is(err, access.ErrDenied) || len(page.Items) != 0 {
		t.Fatal("reader without artifact access", err)
	}
	change := func(c api.DeployConfig) {
		t.Helper()
		review, err := h.svc.ReviewTarget(h.actor, api.TargetReview{Config: c})
		if err != nil {
			t.Fatal(err)
		}
		h.target, err = h.svc.ApplyTarget(h.actor, api.TargetApply{Config: c, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		if page, err := h.svc.Deployments(reader, q); !errors.Is(err, access.ErrConflict) || len(page.Items) != 0 {
			t.Fatal("stale target revision", err)
		}
		q.Revision = h.target.Revision
	}
	c = h.target.DeployConfig
	c.Name = "改名"
	change(c)
	read(second.ID)
	h.svc.Hosts[0].Root = "/srv/elsewhere"
	h.svc.Hosts[0].Revision++
	change(h.target.DeployConfig)
	read("")
	c = h.target.DeployConfig
	c.Remove = true
	change(c)
	if _, err := h.svc.Deployments(reader, q); !errors.Is(err, access.ErrConflict) {
		t.Fatal("detached target", err)
	}
	q.TargetID, q.Revision = original.ID, original.Revision
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if page, err := h.svc.Deployments(reader, q); !errors.Is(err, access.ErrDenied) || len(page.Items) != 0 {
		t.Fatal("revoked machine", err)
	}
}
