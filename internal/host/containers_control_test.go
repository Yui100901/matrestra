package host

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type restartFixture struct {
	control.Engine
	writes int
}

func (f *restartFixture) PlanControl(_ context.Context, id, action string) (docker.Process, error) {
	return docker.Process{ID: id, Name: "app", Status: "running", Image: fixtureImage().Pin("linux/amd64").ID, Generation: "first"}, nil
}
func (f *restartFixture) Control(_ context.Context, before docker.Process, action string) (string, error) {
	if before.Generation != "first" || action != "restart" {
		return "", docker.ErrUnsafe
	}
	f.writes++
	return "running", nil
}

func enableRestartFixture(t *testing.T, h *containerLab) (*restartFixture, api.Binding) {
	t.Helper()
	restart := &restartFixture{Engine: h.runtime}
	old := h.service.Connect
	h.service.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return old(ctx, a, v, p, guard, func(control.Engine) error { return do(restart) })
	}
	return restart, h.bind(t, h.user, h.create(t, "control grant", "containers.read", "containers.control"), domain.Whole)
}

func TestContainerControlRequiresGrantAndIndependentProductionApproval(t *testing.T) {
	for _, stage := range []string{"test", "production"} {
		t.Run(stage, func(t *testing.T) {
			h := newContainerLab(t, stage)
			in := api.ContainerPreview{Target: h.source, ContainerID: strings.Repeat("c", 64), Kind: "restart", Reason: "rollover"}
			if _, err := h.service.Preview(h.actor, in); err == nil {
				t.Fatal("other Docker grants allowed restart")
			}
			restart, grant := enableRestartFixture(t, h)
			queue := func() string {
				v, err := h.service.Preview(h.actor, in)
				if err != nil || v.BeforeState != "running" {
					t.Fatal("plan", err, v)
				}
				if stage == "production" {
					if !slices.Equal(v.Actions, []string{"request"}) {
						t.Fatal(v.Actions)
					}
					pending := h.apply(t, v, h.actor, "request")
					if slices.Contains(pending.Actions, "approve") {
						t.Fatal("self approval")
					}
					h.apply(t, pending, h.reviewer, "approve")
					v = h.get(t, v.ID)
				}
				return h.apply(t, v, h.actor, "execute").ID
			}
			first := queue()
			h.worker.Cycle(t.Context())
			if v := h.get(t, first); v.State != "success" || v.AfterState != "running" || restart.writes != 1 {
				t.Fatal(v.State, v.Outcome)
			}
			second := queue()
			if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
				t.Fatal(err)
			}
			h.worker.Cycle(t.Context())
			if v := h.get(t, second); v.State != "failed" || restart.writes != 1 {
				t.Fatal("revoked operation dispatched", v.State)
			}
		})
	}
}
