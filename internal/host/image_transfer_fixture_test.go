package host

import (
	"context"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Two independent TLS endpoints verify that neither credential ever reaches
// the other origin. The fixtures expose only a synthetic, in-memory image.
type transferRegistry struct {
	written, offline, changed atomic.Bool
	requests, writes, layers  atomic.Int32
}

func (r *transferRegistry) policy(t *testing.T, name, credential string) *control.Registry {
	t.Helper()
	img := fixtureImage()
	pin := img.Pin("linux/amd64")
	prefix := "/v2/team/" + name + "/"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.requests.Add(1)
		user, password, ok := req.BasicAuth()
		if !ok || user != name || password != "secret-"+name {
			t.Error("wrong credential recipient", name)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.offline.Load() {
			http.Error(w, "private failure from "+name, 503)
			return
		}
		if req.URL.Path == "/v2/" && req.Method == "GET" {
			return
		}
		rel, ok := strings.CutPrefix(req.URL.Path, prefix)
		if !ok {
			t.Error("unexpected repository")
			w.WriteHeader(404)
			return
		}
		if req.Method == "GET" {
			var b []byte
			switch rel {
			case "manifests/stable", "manifests/" + pin.Manifest:
				if name != "source" {
					w.WriteHeader(404)
					return
				}
				b = img.Manifest
			case "manifests/copy":
				if name != "target" || !r.written.Load() {
					w.WriteHeader(404)
					return
				}
				b = img.Manifest
			case "blobs/" + pin.ID:
				b = img.Config
			case "blobs/" + domain.Sum(img.Layers[0]):
				r.layers.Add(1)
				b = img.Layers[0]
			default:
				w.WriteHeader(404)
				return
			}
			if strings.HasPrefix(rel, "manifests/") && r.changed.Load() {
				b = append(append([]byte{}, b...), '\n')
			}
			w.Header().Set("Docker-Content-Digest", domain.Sum(b))
			w.Write(b)
			return
		}
		if name != "target" {
			t.Error("attempted to write source")
			w.WriteHeader(403)
			return
		}
		if req.Method == "POST" && rel == "blobs/uploads/" {
			w.Header().Set("Location", prefix+"blobs/uploads/unit-test-upload")
			w.WriteHeader(202)
			return
		}
		raw, err := io.ReadAll(req.Body)
		if err != nil || req.Method != "PUT" {
			w.WriteHeader(400)
			return
		}
		digest := domain.Sum(raw)
		if rel == "manifests/copy" && digest == pin.Manifest {
			r.writes.Add(1)
			r.written.Store(true)
		} else if rel != "blobs/uploads/unit-test-upload" || digest != req.URL.Query().Get("digest") {
			t.Error("unexpected upload")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Docker-Content-Digest", digest)
		w.WriteHeader(201)
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	return &control.Registry{ID: name, Host: strings.TrimPrefix(srv.URL, "https://"), Repository: "team/" + name, Username: name, CAFile: ca, Credential: credential, Version: 1}
}

type transferVault struct {
	h       *containerLab
	revoked string
}

func (v *transferVault) Resolve(_ context.Context, _ *sql.Tx, a access.Subject, id string, use api.VaultUse) (api.VaultUse, error) {
	if a.Member != v.h.user.ID || use.Target == v.revoked || use.Purpose != "delivery" || use.Version != 1 || use.Kind != "connection" {
		return api.VaultUse{}, access.ErrDenied
	}
	for _, p := range v.h.service.Policies {
		if p.Registry.ID != "" && use.Target == "registry."+p.Registry.ID && p.Registry.Credential == id {
			use.ReferenceID = id
			return use, nil
		}
	}
	return api.VaultUse{}, access.ErrDenied
}
func (v *transferVault) WithConsumer(ctx context.Context, a access.Subject, id string, use api.VaultUse, guard func(context.Context, *sql.Tx) error, do func([]byte) error) error {
	if err := v.h.db.Write(ctx, guard); err != nil {
		return err
	}
	if got, err := v.Resolve(ctx, nil, a, id, use); err != nil || got != use {
		return access.ErrDenied
	}
	return do([]byte("secret-" + strings.TrimPrefix(use.Target, "registry.")))
}

type transferDocker struct {
	control.Engine
	image, label   string
	imports, moves int
	lose           bool
}

func (f *transferDocker) TransferTag(context.Context, string, domain.Pin) (string, error) {
	return f.label, nil
}
func (f *transferDocker) MoveTransferTag(_ context.Context, tag, old string, pin domain.Pin) error {
	if !strings.HasSuffix(tag, "/team/source:copy") || old != f.label || f.image != pin.ID {
		return docker.ErrUnsafe
	}
	f.moves++
	f.label = pin.ID
	if f.lose {
		return docker.ErrReply
	}
	return nil
}
func (f *transferDocker) LocalID(_ context.Context, pin domain.Pin) (string, error) {
	if f.image != pin.ID {
		return "", docker.ErrMissing
	}
	return f.image, nil
}
func (f *transferDocker) Import(ctx context.Context, img domain.Image, pin domain.Pin) error {
	if err := img.VerifyContext(ctx, pin); err != nil {
		return err
	}
	f.image = pin.ID
	f.imports++
	return nil
}

type distributionLab struct {
	*containerLab
	src, dst transferRegistry
	daemon   transferDocker
	vault    transferVault
	plan     api.ImageTransferPlan
}

func distributionFixture(t *testing.T) *distributionLab {
	t.Helper()
	f := &distributionLab{containerLab: newContainerLab(t, "test")}
	svc := f.service
	svc.Policies[0].Registry = f.src.policy(t, "source", strings.Repeat("A", 26))
	svc.Policies[1].Registry = f.dst.policy(t, "target", strings.Repeat("B", 26))
	raw, _ := json.Marshal(svc.Policies)
	policies, err := control.Policies(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	svc.Policies = policies
	f.vault.h = f.containerLab
	svc.Vault = &f.vault
	f.daemon.Engine = f.runtime
	connect := svc.Connect
	svc.Connect = func(ctx context.Context, a access.Subject, v remote.Target, p control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return connect(ctx, a, v, p, guard, func(control.Engine) error { return do(&f.daemon) })
	}
	f.plan = api.ImageTransferPlan{Source: f.source, Target: f.destination, SourcePolicy: 1, TargetPolicy: 1, Tag: "stable", TargetTag: "copy", RequestID: "c1bd8608-862f-4dd6-b51d-1f8e23abd8c3"}
	return f
}
func (f *distributionLab) prepare(t *testing.T, p api.ImageTransferPlan, state string) api.ContainerOperation {
	t.Helper()
	v, err := f.service.ImageTransferPreview(f.actor, p)
	if err != nil || v.Transfer == nil || v.State != state || v.BatchID == "" {
		t.Fatal("prepare", v.State, v.Outcome, err)
	}
	return v
}
func (f *distributionLab) run(t *testing.T, o api.ContainerOperation) api.ContainerOperation {
	t.Helper()
	f.apply(t, o, f.actor, "execute")
	f.worker.Cycle(t.Context())
	return f.get(t, o.ID)
}
