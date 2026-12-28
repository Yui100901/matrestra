package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func (f *restartFixture) Inventory(ctx context.Context) (docker.Inventory, error) {
	result, err := f.Engine.Inventory(ctx)
	if err == nil {
		result.Containers[0].Config = &api.ContainerConfig{Service: "orders", Project: "shop", Environment: []string{"PRIVATE"}, Networks: []string{"none"},
			PortBindings: []string{}, Labels: []string{}}
	}
	return result, err
}

func (f *restartFixture) Report(context.Context) api.DockerReport {
	return api.DockerReport{ObservedAt: time.Now().UnixMilli(), Version: "28.1.0",
		Networks: []api.DockerNetwork{{Name: "none", Driver: "null", Subnets: []string{}}},
		Volumes:  []api.DockerUsage{{ID: "old", References: 1, Bytes: 1024}}, Images: []api.DockerUsage{}, Unavailable: []string{}}
}

func (f *restartFixture) PlanRecreation(_ context.Context, op, id, image, user string) (docker.RecreatePlan, api.ContainerRecreation, []domain.Mount, error) {
	backup := "matrestra-old-" + strings.ToLower(op)
	candidate := "matrestra-next-" + strings.ToLower(op)
	old := fixtureImage().Pin("linux/amd64").ID
	data := api.ContainerRecreation{Original: id, PreviousImage: old, BackupName: backup, CandidateName: candidate, Running: true,
		Ports: []string{}, Networks: []string{"none"}}
	return docker.RecreatePlan{Operation: op, Original: id, Name: "app", OriginalImage: old, Image: image, Configuration: domain.Sum([]byte("original")),
			RuntimeUser: user, Backup: backup, CandidateName: candidate, Running: true}, data,
		[]domain.Mount{{Name: "old", Destination: "/data", Writable: true}}, nil
}

func (f *restartFixture) Recreate(_ context.Context, p *docker.RecreatePlan) error {
	p.Candidate = strings.Repeat("b", 64)
	f.writes++
	return nil
}
func (f *restartFixture) PlanRecovery(_ context.Context, p docker.RecreatePlan) (string, error) {
	if p.Candidate != strings.Repeat("b", 64) || p.Original != strings.Repeat("c", 64) {
		return "", docker.ErrConflict
	}
	return domain.Sum([]byte("replaced")), nil
}
func (f *restartFixture) Recover(_ context.Context, p docker.RecreatePlan) error {
	if p.Replacement != domain.Sum([]byte("replaced")) {
		return docker.ErrProcessChanged
	}
	f.writes++
	return nil
}

func TestContainerRecreationAndRecoveryBoundToHost(t *testing.T) {
	h := newContainerLab(t, "test")
	input := api.ContainerPreview{Kind: "recreate", ContainerID: strings.Repeat("c", 64), Image: domain.Sum([]byte("new")), Target: h.source, Reason: "repair"}
	if _, err := h.service.Preview(h.actor, input); err == nil {
		t.Fatal("missing control permission")
	}
	fixture, _ := enableRestartFixture(t, h)
	apply := func() api.ContainerOperation {
		t.Helper()
		preview, err := h.service.Preview(h.actor, input)
		if err != nil || preview.Recreation == nil || preview.Name != "app" || preview.Recreation.Original != strings.Repeat("c", 64) || len(preview.Mounts) != 1 {
			t.Fatal("preview", err, preview)
		}
		h.apply(t, preview, h.actor, "execute")
		h.worker.Cycle(t.Context())
		result := h.get(t, preview.ID)
		if result.State != "success" || result.AfterState != "running" || result.Recreation.Candidate != strings.Repeat("b", 64) {
			t.Fatal("switch", result)
		}
		return result
	}
	first := apply()
	input = api.ContainerPreview{Kind: "recover", Target: h.destination, PackageID: first.ID, Reason: "restore"}
	if _, err := h.service.Preview(h.actor, input); err == nil {
		t.Fatal("cross-engine recovery")
	}
	input.Target = h.source
	recovered := apply()
	if !recovered.Recreation.Restored || recovered.Image != first.Recreation.PreviousImage || fixture.writes != 2 {
		t.Fatal("missing restoration")
	}
}
