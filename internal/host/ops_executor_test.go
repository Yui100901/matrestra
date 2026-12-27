package host

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	op "github.com/Yui100901/matrestra/internal/modules/ops/app"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
)

func TestOpsExecutorHandshake(t *testing.T) {
	for _, failure := range []error{preflight.ErrPlatform, preflight.ErrBootstrap} {
		t.Run(preflight.Code(failure), func(t *testing.T) {
			r := operations(t)
			ch := api.OpsChange{Action: "run", Definition: sampleOps()}
			original := r.svc.Invoke
			fail := func(ctx context.Context, c op.Call, guard op.Guard) (api.OpsResult, error) {
				return api.OpsResult{}, fmt.Errorf("sensitive diagnostic: %w", failure)
			}
			r.svc.Invoke = fail
			if _, err := r.svc.Preview(r.actor, ch); !errors.Is(err, failure) {
				t.Fatal("masked error class", err)
			}
			r.svc.Invoke = original
			id := applyOps(t, r.svc, r.actor, ch).RunID
			r.svc.Invoke = fail
			d := r.cycle(t, id)
			v := d.Results[0]
			if d.Summary.Status != "paused" || d.Summary.Unconfirmed != 0 || d.Summary.Pending != 4 || v.Status != "blocked" || v.Retryable || v.Stderr == "" || strings.Contains(v.Stderr, "sensitive") {
				t.Fatal(d.Summary, v)
			}
			if len(r.calls) != 0 {
				t.Fatal("dispatched a command after handshake failure")
			}
		})
	}
}
