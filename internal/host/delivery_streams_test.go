package host

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryStreamOwners(t *testing.T) {
	h := newDelivery(t, "delivery.artifacts", "delivery.prune")
	h.svc.Graph = graphService(t, h.roleLab)
	me, err := h.s.Me(h.actor)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	space := me.Space.ID
	pin, err := h.svc.Lock(h.actor, api.RepoRef{ProjectID: h.set.ProjectID, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	var ref []byte
	if err := h.db.Read().QueryRowContext(ctx, "SELECT content FROM delivery_locks WHERE space_id=? AND id=?", space, pin.ID).Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if n, sum, err := blob.Describe(ref); err != nil || sum != pin.Digest || n != pin.Bytes {
		t.Fatal("lock reference", n, sum, err)
	}
	source := blob.Key{Space: space, ID: pin.ID}
	data := bytes.Repeat([]byte("abc"), 1<<18)
	file := h.seedArtifactData(t, space, 31, data)
	// Legacy inline JSON remains readable. Move only the test fixture to the
	// new format, preserving the exact identity and pruning policy.
	if v, err := h.svc.Verify(h.actor, file); err != nil || !v.Valid {
		t.Fatal("old artifact", v, err)
	}
	body := domain.Content{Files: []domain.File{{Data: data}}}
	item := blob.Key{Space: space, ID: file.ID, Artifact: true}
	pointer, err := item.Put(ctx, h.db, body.Encode)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.db.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delivery_artifacts SET content=? WHERE space_id=? AND id=?", pointer, space, file.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RecoverStreams(ctx); err != nil {
		t.Fatal(err)
	}
	if v, err := h.svc.Verify(h.actor, file); err != nil || !v.Valid || v.Artifact.Digest != gitstore.Digest(data) {
		t.Fatal("streamed artifact", err)
	}
	proof, err := h.svc.ReviewPrune(h.actor, api.ArtifactReview{Ref: file})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Prune(h.actor, api.ArtifactApply{Ref: file, Token: proof.Token}); err != nil {
		t.Fatal(err)
	}
	if _, err := item.Open(ctx, h.db, pointer); err == nil {
		t.Fatal("unreferenced file survived prune")
	}
	if _, err := h.svc.Verify(h.actor, file); !errors.Is(err, access.ErrConflict) {
		t.Fatal(err)
	}
	r, err := source.Open(ctx, h.db, ref)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	locked, err := io.ReadAll(r)
	if err != nil || gitstore.Digest(locked) != pin.Digest {
		t.Fatal("unrelated source lost", err)
	}
}
