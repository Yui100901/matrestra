package host

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type stackFixture struct {
	control.Engine
	last              docker.ComposePlan
	behavior          string
	releases, queries int
}

func (f *stackFixture) Compose(_ context.Context, p docker.ComposePlan, lookup bool) (docker.ComposeReceipt, error) {
	if !p.Valid() || len(p.Services) != 2 || p.Services[1].Depends["db"] != "service_healthy" || len(p.Services[1].Environment) != 1 || p.Services[1].Environment[0] != "WEB_VALUE=private-setting-value" {
		return docker.ComposeReceipt{}, docker.ErrUnsafe
	}
	f.last = p
	if lookup {
		f.queries++
	} else {
		f.releases++
	}
	if !lookup {
		switch f.behavior {
		case "refuse":
			return docker.ComposeReceipt{}, docker.ErrUnsafe
		case "lost":
			return docker.ComposeReceipt{}, docker.ErrComposeUncertain
		case "restore", "fake":
			old := append([]docker.ComposeInstance(nil), p.Previous...)
			for i := range old {
				old[i].Configuration = domain.Sum([]byte("restart-" + old[i].ID))
			}
			if f.behavior == "fake" {
				old = nil
			}
			return docker.ComposeReceipt{Instances: old}, docker.ErrRestored
		}
	}
	r := docker.ComposeReceipt{Configuration: p.Digest()}
	for i, s := range p.Services {
		r.Instances = append(r.Instances, docker.ComposeInstance{Service: s.Name, Name: s.Container, Image: s.Image, ID: strings.TrimPrefix(domain.Sum([]byte(p.Operation+s.Name)), "sha256:"), Operation: p.Operation, Configuration: domain.Sum([]byte(s.Name)), Health: "healthy"})
		if !lookup && f.behavior == "foreign" && i == 1 {
			r.Instances[i].Name = "other"
		}
	}
	return r, nil
}

func composeLab(t *testing.T, stage string) (*containerLab, *stackFixture, api.ComposeManifest) {
	t.Helper()
	h := newContainerLab(t, stage)
	h.svc.Graph = h.graphs
	h.svc.Variables = func(_ context.Context, _ *sql.Tx, _ access.Subject, s api.SettingScope) ([]api.Setting, error) {
		if s.ProjectID != h.source.ProjectID || s.Environment != h.target.Machine.Environment {
			return nil, access.ErrDenied
		}
		return []api.Setting{{Name: "PROJECT_VALUE", Value: "private-setting-value", SettingRef: api.SettingRef{ID: "project-var", Version: 1}}}, nil
	}
	f := &stackFixture{Engine: h.runtime}
	old := h.service.Connect
	h.service.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		err := old(ctx, a, v, p, guard, func(control.Engine) error { return do(f) })
		if err == nil && f.behavior == "transport" {
			return errors.New("connection lost after switch")
		}
		return err
	}
	m := api.ComposeManifest{ProjectID: h.source.ProjectID, Name: "shop", Services: []api.ComposeService{
		{Name: "db", Container: "shop-db-1", Volumes: []string{"data:/data:rw"}},
		{Name: "web", Container: "shop-web-1", Depends: []api.ComposeDependency{{Name: "db", Healthy: true}}, Ports: []string{"127.0.0.1:8000:80/tcp"}, Environment: []api.ComposeVariable{{Name: "WEB_VALUE", Variable: "PROJECT_VALUE"}}},
	}}
	if _, err := h.service.FreezeCompose(h.actor, m); !errors.Is(err, access.ErrDenied) {
		t.Fatal("missing control permission", err)
	}
	h.bind(t, h.user, h.create(t, "release control", "containers.read", "containers.control"), iam.Whole)
	return h, f, m
}

func stackNode(h *containerLab, ref api.ComposeRef) api.GraphNode {
	return containerNode(h.source, "compose", literalInput("definition", ref.ID), literalInput("image1", domain.Sum([]byte("db"))), literalInput("image2", domain.Sum([]byte("web"))))
}
func runStack(t *testing.T, h *containerLab, node api.GraphNode) api.ContainerOperation {
	t.Helper()
	run := h.runContainers(t, node)
	list, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range list.Items {
		if o.RunID != run.Run.ID {
			continue
		}
		raw, err := json.Marshal(o)
		if err != nil || bytes.Contains(raw, []byte("private-setting-value")) || (o.State == "success") != (run.Run.Status == "success") {
			t.Fatal("incorrect public receipt", o.State, run.Run.Status)
		}
		if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
			var snapshot []byte
			if err := tx.QueryRowContext(ctx, "SELECT snapshot FROM containers_operations WHERE space_id=? AND id=?", h.space, o.ID).Scan(&snapshot); err != nil {
				return err
			}
			if bytes.Contains(snapshot, []byte("private-setting-value")) {
				return errors.New("plaintext value in snapshot")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return h.get(t, o.ID)
	}
	t.Fatal("missing release receipt", run.Run.Status, run.Steps)
	return api.ContainerOperation{}
}
func TestManagedComposeRelease(t *testing.T) {
	for _, stage := range []string{"test", "production"} {
		t.Run(stage, func(t *testing.T) {
			h, f, m := composeLab(t, stage)
			q, err := h.service.FreezeCompose(h.actor, m)
			if err != nil {
				t.Fatal(err)
			}
			if other, err := h.service.FreezeCompose(h.actor, m); err != nil || other != q || !domain.Digest(q.ID) {
				t.Fatal("not idempotent", err)
			}
			if got, err := h.service.ComposeManifest(h.actor, q); err != nil || got.Name != m.Name || len(got.Services) != 2 {
				t.Fatal("read", err)
			}
			bad := q
			bad.ProjectID = "missing"
			if _, err := h.service.ComposeManifest(h.actor, bad); err == nil {
				t.Fatal("crossed project")
			}
			node := stackNode(h, q)
			first := runStack(t, h, node)
			if first.State != "success" || first.Compose == nil || first.Compose.Previous != "" || len(first.Compose.Services) != 2 || first.Compose.Services[1].Health != "healthy" || f.releases != 1 {
				t.Fatal("initial release", first.State, first.Outcome, f.releases)
			}
			if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, "UPDATE containers_stacks SET stage='other' WHERE space_id=? AND project_id=? AND name=?", h.space, q.ProjectID, m.Name)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if run := h.runContainers(t, node); run.Run.Status == "success" || f.releases != 1 {
				t.Fatal("another stage adopted existing stack")
			}
			if err := h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, "UPDATE containers_stacks SET stage=? WHERE space_id=? AND project_id=? AND name=?", stage, h.space, q.ProjectID, m.Name)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			f.behavior = "restore"
			r := runStack(t, h, node)
			if r.State != "failed" || r.Outcome != "restored_original" || r.Compose.Previous != first.ID || f.releases != 2 {
				t.Fatal("rollback", r.State, r.Outcome)
			}
			f.behavior = ""
			next := runStack(t, h, node)
			if next.State != "success" || next.Compose.Previous != first.ID || f.releases != 3 || f.last.Previous[0].Configuration != domain.Sum([]byte("restart-"+first.Compose.Services[0].ContainerID)) {
				t.Fatal("stale previous", next.State, next.Outcome)
			}
			f.behavior = "refuse"
			if r = runStack(t, h, node); r.State != "failed" || r.Outcome != "compose_refused" {
				t.Fatal("refusal", r.State, r.Outcome)
			}
			f.behavior = "fake"
			if r = runStack(t, h, node); r.State != "review" {
				t.Fatal("accepted unverifiable rollback", r.State, r.Outcome)
			}
		})
	}
}
func TestManagedComposeInspection(t *testing.T) {
	for _, behavior := range []string{"lost", "transport", "foreign"} {
		t.Run(behavior, func(t *testing.T) {
			h, f, m := composeLab(t, "test")
			q, err := h.service.FreezeCompose(h.actor, m)
			if err != nil {
				t.Fatal(err)
			}
			f.behavior = behavior
			r := runStack(t, h, stackNode(h, q))
			if r.State != "review" || f.releases != 1 {
				t.Fatal("lost effect", r.State, r.Outcome, f.releases)
			}
			f.behavior = ""
			h.apply(t, r, h.actor, "inspect")
			h.worker.Cycle(t.Context())
			result := h.get(t, r.ID)
			if result.State != "success" || f.releases != 1 || f.queries != 1 {
				t.Fatal("query must not mutate", result.State, result.Outcome, f.releases, f.queries)
			}
		})
	}
}
