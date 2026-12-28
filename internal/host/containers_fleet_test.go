package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	images "github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

// In-memory engines only. No command, socket or remote Docker access.
type fleetEngine struct {
	control.Engine
	server, image string
	writes        int
}

func (f *fleetEngine) Inventory(ctx context.Context) (docker.Inventory, error) {
	v, err := f.Engine.Inventory(ctx)
	v.Images = append(v.Images, docker.ImageItem{ID: f.image, Platform: "linux/amd64"})
	v.Volumes = append(v.Volumes, docker.VolumeItem{Name: "loose", Driver: "local", Local: true, Identity: images.Sum([]byte(f.server))})
	return v, err
}
func (f *fleetEngine) Report(context.Context) api.DockerReport {
	return api.DockerReport{Version: "fixture", ObservedAt: 1,
		Images:  []api.DockerUsage{{ID: f.image, References: 0}},
		Volumes: []api.DockerUsage{{ID: "loose"}}}
}
func (f *fleetEngine) PlanImage(_ context.Context, id, action, tag string) (docker.ImageMutation, error) {
	if id != f.image || action != "remove" || tag != "" {
		return docker.ImageMutation{}, docker.ErrUnsafe
	}
	return docker.ImageMutation{ID: id, Action: action, Generation: f.server}, nil
}
func (f *fleetEngine) ChangeImage(_ context.Context, before docker.ImageMutation) error {
	if before.Generation != f.server {
		return docker.ErrUnsafe
	}
	f.writes++
	return nil
}
func (f *fleetEngine) PlanVolume(_ context.Context, name string) (string, error) {
	if name != "loose" {
		return "", docker.ErrUnsafe
	}
	return images.Sum([]byte(f.server)), nil
}
func (f *fleetEngine) RemoveVolume(_ context.Context, name, identity string) error {
	if name != "loose" || identity != images.Sum([]byte(f.server)) {
		return docker.ErrUnsafe
	}
	f.writes++
	return nil
}

func TestContainerServerFleetKeepsPerResourceAuthorization(t *testing.T) {
	h := newContainerLab(t, "test")
	s := h.service
	s.Policies = nil
	s.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := h.svc.Freeze(ctx, tx, a, id)
		identity := sha256.Sum256([]byte(id))
		v.Binding.Trusted.Fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(identity[:])
		return v, err
	}
	engines := map[string]*fleetEngine{}
	old := s.Connect
	s.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return old(ctx, a, v, p, guard, func(control.Engine) error { return do(engines[v.Binding.NodeID]) })
	}
	s.Discover = func(ctx context.Context, _ access.Subject, m remote.Target, guard control.Guard, do func(*ssh.Client) error) error {
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		return do(&ssh.Client{Conn: dockerProbeConn{engine: "engine-" + m.Binding.NodeID}})
	}
	grant := h.bind(t, h.user, h.create(t, "fleet", "containers.read", "containers.bind", "containers.control"), domain.Whole)
	setup := func() api.ServerDocker {
		t.Helper()
		id := rand.Text()
		engines[id] = &fleetEngine{Engine: h.runtime, server: id, image: "sha256:" + strings.Repeat("a", 64)}
		ready, err := s.ServerDockerReview(h.actor, api.ServerDockerConfig{ServerID: id, Enabled: true, Control: true, Images: true, Socket: "/var/run/docker.sock", RuntimeUser: "1000:1000"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.ServerDockerApply(h.actor, ready); err != nil {
			t.Fatal(err)
		}
		v, err := s.ServerDocker(h.actor, api.NodeRef{ID: id})
		if err != nil || !v.Ready || !v.CanImage || !v.CanControl {
			t.Fatal("server not ready", err)
		}
		return v
	}
	first, second := setup(), setup()
	report, err := s.Report(h.actor, first.Target)
	if err != nil || report.Report == nil || report.Report.Version != "fixture" {
		t.Fatal("report", err)
	}
	requestID := "7f473e61-f0eb-42a4-a673-4243c84e8c5a"
	image := api.ContainerPreview{BatchID: requestID, Target: first.Target, Kind: "remove", Image: engines[first.Config.ServerID].image, Reason: "fleet image"}
	volume := api.ContainerPreview{BatchID: requestID, Target: second.Target, Kind: "remove_volume", Name: "loose", Reason: "fleet volume"}
	if _, err := s.Preview(h.actor, volume); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("missing volume generation", err)
	}
	volume.VolumeIdentity = report.Volumes[1].Identity
	if _, err := s.Preview(h.actor, volume); err == nil {
		t.Fatal("wrong volume generation admitted")
	}
	live, err := s.Report(h.actor, second.Target)
	if err != nil || len(live.Volumes) != 2 || live.Volumes[1].Identity == "" {
		t.Fatal("missing live generation", err)
	}
	volume.VolumeIdentity = live.Volumes[1].Identity
	bad := image
	bad.Target = h.source
	if _, err := s.Preview(h.actor, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("forged project batch", err)
	}
	bad = image
	bad.Kind = "protect_image"
	if _, err := s.Preview(h.actor, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unrelated action", err)
	}
	bad = image
	bad.BatchID = "forged"
	if _, err := s.Preview(h.actor, bad); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid request ID", err)
	}
	a, err := s.Preview(h.actor, image)
	if err != nil {
		t.Fatal("image", err)
	}
	b, err := s.Preview(h.actor, volume)
	if err != nil || a.BatchID == "" || a.BatchID == requestID || a.BatchID != b.BatchID || a.ID == b.ID {
		t.Fatal("batch association", err)
	}
	if _, err = s.Report(h.reviewer, first.Target); err == nil {
		t.Fatal("unauthorized report")
	}
	query := api.ServerDockerQuery{ServerID: first.Config.ServerID}
	if _, err = s.ServerDockerRecords(h.reviewer, query); err == nil {
		t.Fatal("unauthorized history")
	}
	page, err := s.ServerDockerRecords(h.actor, query)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != a.ID || page.Items[0].BatchID != b.BatchID {
		t.Fatal("history escaped selected server", err)
	}
	if _, err = s.PreviewDecision(h.reviewer, api.ContainerDecision{ContainerRef: a.ContainerRef, Action: "execute"}); err == nil {
		t.Fatal("other actor confirmed a cleanup")
	}
	pin := image
	pin.Kind, pin.BatchID = "protect_image", ""
	retain, err := s.Preview(h.actor, pin)
	if err != nil {
		t.Fatal("protection", err)
	}
	h.apply(t, retain, h.actor, "execute")
	if _, err = s.PreviewDecision(h.actor, api.ContainerDecision{ContainerRef: a.ContainerRef, Action: "execute"}); err == nil {
		t.Fatal("newly protected resource remained eligible")
	}
	h.apply(t, b, h.actor, "execute")
	h.worker.Cycle(t.Context())
	if engines[first.Config.ServerID].writes != 0 || engines[second.Config.ServerID].writes != 1 {
		t.Fatal("cross-engine write")
	}
	if err = h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Preview(h.actor, volume); err == nil {
		t.Fatal("lost control grant ignored")
	}
}
