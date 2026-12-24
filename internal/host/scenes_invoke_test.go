//go:build iot || rooms || flows || complete

package host

import (
	"crypto/rand"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func callScene(o api.SceneOperation, values string) api.SceneInvoke {
	return api.SceneInvoke{Operation: o.Ref, BindingRevision: o.BindingRevision, Key: rand.Text(), InputsJSON: values}
}

func (h *roomLab) run(t *testing.T, in api.SceneInvoke, want string) api.SceneInvocation {
	t.Helper()
	v, err := h.ops.Invoke(h.ctx, in)
	if err != nil || v.State != want || v.ID == "" || len(v.Calls) == 0 || v.Calls[0].Operation != in.Operation || v.Calls[0].BindingRevision != in.BindingRevision {
		t.Fatal("run", err, v)
	}
	return v
}

func (h *roomLab) result(t *testing.T, id, want string) api.SceneInvocation {
	t.Helper()
	v, err := h.ops.Get(h.ctx, api.RunRef{ID: id})
	if err != nil || v.State != want || v.ID != id {
		t.Fatal("result", err, v)
	}
	return v
}

func (h *roomLab) noCall(t *testing.T, in api.SceneInvoke) {
	t.Helper()
	if got, err := h.ops.Invoke(h.ctx, in); err == nil || got.ID != "" {
		t.Fatal("unexpected invocation", got)
	}
}
