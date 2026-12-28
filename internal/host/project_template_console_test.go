//go:build delivery || complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	enginehttp "github.com/Yui100901/matrestra/internal/modules/engine/http"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
)

// The console uses the actual project, delivery and graph endpoints. Both
// repositories are local fixtures. There is deliberately no running worker.
func crossProjectTemplateConsole(t *testing.T, tag string) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	h := newTransferTemplateLab(t)
	h.bus.Now = time.Now
	if err := h.s.ConfigureAuthenticator(h.keyFor(t, app.AuthenticatorKey)); err != nil {
		t.Fatal(err)
	}
	r := router(func() bool { return true })
	mountIdentity(ctx, r, h.s, h.Manager, nil)
	protected := r.With(iamhttp.Protect(h.s))
	projectshttp.Mount(protected, h.service)
	deliveryhttp.Mount(protected, h.svc)
	enginehttp.Mount(protected, h.graph)
	dir := filepath.Join("..", "..", "web")
	root, err := mountConsole(r, filepath.Join(dir, "dist-"+tag))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	srv := httptest.NewServer(r)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "tests/template-project-live.mjs")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TEST_TEMPLATE_URL="+srv.URL, "TEST_TEMPLATE_LOGIN="+operatorProof().Password,
		"TEST_TEMPLATE_PROJECT="+h.to.id, "TEST_TEMPLATE_CHAIN="+h.query.Target.ID, "TEST_TEMPLATE_ORIGIN="+h.query.Source.ID)
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("template %s: %v\n%s", tag, err, data)
	}
	if err = h.db.View(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var revision, latest, runs int
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT revision,latest,draft,(SELECT count(*) FROM engine_runs WHERE space_id=?1)
 FROM engine_graphs WHERE space_id=?1 AND id=?2`, h.space, h.query.Target.ID).Scan(&revision, &latest, &raw, &runs)
		if err != nil {
			return err
		}
		var draft api.GraphDraft
		if json.Unmarshal(raw, &draft) != nil || revision != 2 || latest != 0 || runs != 0 || len(draft.Nodes) != 7 || len(draft.Nodes[3].Sources) != 0 {
			t.Error("unexpected template side effect")
			return nil
		}
		h.secretFree(t, draft)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
}
