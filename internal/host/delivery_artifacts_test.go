package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestArtifactVerificationAndRetention(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts", "delivery.prune", "engine.create", "engine.read", "engine.edit")
	g := graphService(t, h.roleLab)
	h.svc.Graph = g
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	seed := func(days int) api.ArtifactRef { return h.seedArtifact(t, me.Space.ID, days) }
	preview := func(ref api.ArtifactRef) (api.Ticket, error) {
		return h.svc.ReviewPrune(h.actor, api.ArtifactReview{Ref: ref})
	}
	young := seed(29)
	if _, err = preview(young); !errors.Is(err, access.ErrConflict) {
		t.Fatal("age floor", err)
	}
	ref := seed(31)
	ticket, err := preview(ref)
	if err != nil {
		t.Fatal(err)
	}
	d := graphSequence(api.GraphNode{ID: "test", Type: "engine.wait", Version: 1})
	d.Nodes[0].Parameters = []api.GraphPort{{Name: "file", Kind: "artifact", Default: &ref.ID}}
	if _, err = g.Save(h.actor, api.SaveGraph{Name: "引用", Draft: d}); err != nil {
		t.Fatal(err)
	}
	if err = h.svc.Prune(h.actor, api.ArtifactApply{Ref: ref, Token: ticket.Token}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reference appeared after proof", err)
	}
	if v, err := h.svc.Verify(h.actor, ref); err != nil || !v.Valid || !v.Retained || v.Retention != "graph" {
		t.Fatal(v, err)
	}
	free := seed(32)
	if err = h.svc.Prune(h.actor, api.ArtifactApply{Ref: free}); err == nil {
		t.Fatal("pruned silently")
	}
	if err = h.svc.Prune(h.actor, api.ArtifactApply{Ref: free, Token: ticket.Token}); err == nil {
		t.Fatal("different original")
	}
	cancelled, err := preview(free)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.s.CancelConfirmation(h.actor, api.CancelTicket{Token: cancelled.Token}); err != nil {
		t.Fatal(err)
	}
	if err = h.svc.Prune(h.actor, api.ArtifactApply{Ref: free, Token: cancelled.Token}); err == nil {
		t.Fatal("cancelled deletion")
	}
	ok, err := preview(free)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.svc.Prune(h.actor, api.ArtifactApply{Ref: free, Token: ok.Token}); err != nil {
		t.Fatal("unreferenced", err)
	}
	if _, err = h.svc.Verify(h.actor, free); !errors.Is(err, access.ErrConflict) {
		t.Fatal("missing original", err)
	}
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delivery_artifacts SET content=? WHERE space_id=? AND id=?", []byte("{}"), me.Space.ID, ref.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if v, err := h.svc.Verify(h.actor, ref); err != nil || v.Valid || len(v.Checks) != 2 || v.Checks[0].Valid {
		t.Fatal("altered", v, err)
	}
}

func (h *deliveryLab) seedArtifact(t *testing.T, space string, days int) api.ArtifactRef {
	t.Helper()
	return h.seedArtifactData(t, space, days, []byte("abc"))
}

func (h *deliveryLab) seedArtifactData(t *testing.T, space string, days int, data []byte) api.ArtifactRef {
	t.Helper()
	at := h.bus.Now().Add(-time.Duration(days) * 24 * time.Hour).UnixMilli()
	v := api.Artifact{Pins: []api.RepoPin{}, ProjectID: h.set.ProjectID, BuildID: rand.Text(), ID: rand.Text(), RunID: rand.Text(), Product: api.BuildProduct{Kind: "file", Name: "app", Path: "app"}, Digest: gitstore.Digest(data), Bytes: int64(len(data)), Entries: 1, Platform: "linux/amd64", CreatedAt: at}
	v.Location = "delivery/" + v.ID
	raw, _ := json.Marshal(v)
	blob, _ := json.Marshal(domain.Content{Digest: v.Digest, Files: []domain.File{{Data: data}}})
	if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_artifacts(space_id,project_id,id,build_id,created_at,digest,metadata,content) VALUES(?,?,?,?,?,?,?,?)", space, v.ProjectID, v.ID, v.BuildID, at, v.Digest, raw, blob)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return api.ArtifactRef{ProjectID: v.ProjectID, ID: v.ID}
}
