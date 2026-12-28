package host

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Expose both immutable aliases and an unused volume. Docker alone reports
// no consumers. The durable application references must still prevent a
// manual or batch cleanup. The fake never opens a Docker socket.
type referenceEngine struct{ *fleetEngine }

func (f *referenceEngine) Inventory(context.Context) (docker.Inventory, error) {
	pin := fixtureImage().Pin("linux/amd64")
	return docker.Inventory{
		Images:  []docker.ImageItem{{ID: pin.ID, Platform: pin.Platform}, {ID: pin.Manifest, Platform: pin.Platform}},
		Volumes: []docker.VolumeItem{{Name: "old", Local: true, Driver: "local"}, {Name: "new", Local: true, Driver: "local"}},
	}, nil
}
func (f *referenceEngine) PlanVolume(_ context.Context, name string) (string, error) {
	if name != "old" {
		return "", docker.ErrUnsafe
	}
	return domain.Sum([]byte(name)), nil
}

func TestContainerReferencesBackupAndTransfer(t *testing.T) {
	h := newContainerLab(t, "test")
	enableRestartFixture(t, h)
	id := fixtureImage().Pin("linux/amd64").ID
	fake := &referenceEngine{&fleetEngine{Engine: h.runtime, image: id, server: "test"}}
	old := h.service.Connect
	h.service.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return old(ctx, a, v, p, guard, func(control.Engine) error { return do(fake) })
	}
	image := api.ContainerPreview{Kind: "remove", Target: h.source, Image: id, Reason: "镜像占用核对"}
	volume := api.ContainerPreview{Kind: "remove_volume", Target: h.source, Name: "old", Reason: "卷占用核对"}
	plans := []api.ContainerOperation{}
	for _, in := range []api.ContainerPreview{image, volume} {
		op, err := h.service.Preview(h.actor, in)
		if err != nil {
			t.Fatal("unused", in.Kind, err)
		}
		plans = append(plans, op)
	}
	queued := h.apply(t, h.capture(t), h.actor, "execute")
	check := func(target api.ContainerTarget, first, second, image string) {
		t.Helper()
		v, err := h.service.Inventory(h.actor, target)
		if err != nil || len(v.Images) != 2 || len(v.Volumes) != 2 {
			t.Fatal("inventory", err)
		}
		match := func(actual []string, want string) {
			t.Helper()
			if want == "" && len(actual) != 0 || want != "" && !slices.Equal(actual, []string{want}) {
				t.Fatal("wrong engine or asset reference", actual, want)
			}
		}
		match(v.Volumes[0].References, first)
		match(v.Volumes[1].References, second)
		match(v.Images[0].References, image)
		if image == "backup" {
			match(v.Images[1].References, image)
		}
	}
	check(h.source, "transfer", "", "transfer")
	check(h.destination, "", "", "")
	h.worker.Cycle(t.Context())
	backup := h.get(t, queued.ID)
	if backup.State != "success" {
		t.Fatal("capture", backup.Outcome)
	}
	check(h.source, "backup", "", "backup")
	// The engine lock is free now. A stale cleanup preview still cannot be used.
	for _, plan := range plans {
		if _, err := h.service.PreviewDecision(h.actor, api.ContainerDecision{ContainerRef: plan.ContainerRef, Action: "execute"}); !errors.Is(err, access.ErrConflict) {
			t.Fatal("confirmed after new backup", plan.Kind, err)
		}
	}
	for _, in := range []api.ContainerPreview{image, volume} {
		if _, err := h.service.Preview(h.actor, in); !errors.Is(err, access.ErrConflict) {
			t.Fatal("preview bypass", in.Kind, err)
		}
	}
	restore := h.apply(t, h.restore(t, queued.ID), h.actor, "execute")
	check(h.destination, "", "transfer", "transfer")
	h.worker.Cycle(t.Context())
	if op := h.get(t, restore.ID); op.State != "success" {
		t.Fatal("restore", op.Outcome)
	}
	check(h.destination, "", "", "")
	check(h.source, "backup", "", "backup")
	if fake.writes != 0 {
		t.Fatal("unexpected cleanup")
	}
}

func TestContainerReferencesRecreation(t *testing.T) {
	h := newContainerLab(t, "test")
	enableRestartFixture(t, h)
	input := api.ContainerPreview{Kind: "recreate", Target: h.source, ContainerID: strings.Repeat("c", 64), Image: domain.Sum([]byte("candidate")), Reason: "recovery"}
	preview, err := h.service.Preview(h.actor, input)
	if err != nil {
		t.Fatal(err)
	}
	h.apply(t, preview, h.actor, "execute")
	v, err := h.service.Inventory(h.actor, h.source)
	if err != nil || len(v.Images) != 1 || len(v.Volumes) != 1 || !slices.Equal(v.Images[0].References, []string{"recovery"}) || !slices.Equal(v.Volumes[0].References, []string{"recovery"}) {
		t.Fatal("missing recovery references", err)
	}
	h.worker.Cycle(t.Context())
	v, err = h.service.Inventory(h.actor, h.source)
	if err != nil || len(v.Images[0].References) != 0 || len(v.Volumes[0].References) != 0 {
		t.Fatal("in-flight references retained", err)
	}
}
