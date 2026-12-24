package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"reflect"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai/draft"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestAssistantRecoverDraft(t *testing.T) {
	h := assistantToolsLab(t)
	for _, publish := range []bool{false, true} {
		target := h.createTarget(t, graphExample())
		ref := api.GraphRef{ID: target.ID}
		prior, err := h.graphs.Detail(h.editor, ref)
		if err != nil || prior.Replaced != nil {
			t.Fatal(err)
		}
		candidate := api.SaveGraph{ID: target.ID, Name: target.Name, Revision: target.Revision, Draft: draft.Template(draft.Infer("并行等待"))}
		preview, err := h.graphs.Preview(h.editor, candidate)
		if err != nil || preview.Plan == nil {
			t.Fatal("preview", err)
		}
		op := rand.Text()
		err = h.s.Run(h.editor, "ai.recovery.test", "ai.propose", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			_, err := h.graphs.SaveReviewedDraft(ctx, tx, a, candidate, preview.Plan.Digest, op)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if viewer, err := h.graphs.Detail(h.reviewer, ref); err != nil || viewer.Replaced != nil {
			t.Fatal("prior draft leaked to reader", err)
		}
		detail, err := h.graphs.Detail(h.editor, ref)
		if err != nil || detail.Revision != 2 || detail.Replaced == nil || detail.Replaced.Revision != 1 ||
			detail.Replaced.OperationID != op || !reflect.DeepEqual(detail.Replaced.Draft, prior.Draft) {
			t.Fatal("no checkpoint", err)
		}
		if publish {
			if _, err = h.graphs.Publish(h.editor, api.PublishGraph{ID: target.ID, Revision: 2, Digest: preview.Plan.Digest}); err != nil {
				t.Fatal(err)
			}
		} else {
			restore := api.SaveGraph{ID: target.ID, Name: target.Name, Revision: detail.Revision, Draft: detail.Replaced.Draft}
			if _, err = h.graphs.Save(h.editor, restore); err != nil {
				t.Fatal(err)
			}
			if _, err = h.graphs.Save(h.editor, restore); err == nil {
				t.Fatal("stale undo overwrote a newer revision")
			}
		}
		result, err := h.graphs.Detail(h.editor, ref)
		if err != nil || result.Replaced != nil {
			t.Fatal("checkpoint persisted after save or publication", err)
		}
		if !publish && (!reflect.DeepEqual(result.Draft, prior.Draft) || result.Latest != 0 || result.Revision != 3) {
			t.Fatal("restore did not use manual draft command")
		}
	}
}
