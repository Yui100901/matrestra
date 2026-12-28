package host

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"golang.org/x/crypto/ssh"
)

func TestSSHMountAuthorizedDeploymentAndPayload(t *testing.T) {
	h := newTransfers(t, "test")
	s := h.svc
	_, reader, _ := h.operator(t, "mountviewer", "projects.read", "delivery.read", "delivery.artifacts")
	_, denied, _ := h.operator(t, "noartifacts", "projects.read", "delivery.read")
	machine, err := s.Freeze(h.actor, nil, access.Subject{}, "remote")
	if err != nil {
		t.Fatal(err)
	}
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	sources := func(ctx context.Context, b api.SSHBinding) []contract.MountSource {
		t.Helper()
		var got contract.MountSources
		err := s.Run(ctx, "ssh.mount_attribution", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			var err error
			got, err = s.MountSources(ctx, tx, a, b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return got.Objects
	}
	items := sources(reader, machine.Binding)
	slot := path.Join(h.target.Path, "versions", ref.ID)
	if len(items) != 2 || items[0].Item.Deployment != ref.ID || items[0].Paths[0] != slot || items[1].Paths[0] != slot+"/payload" ||
		items[1].Item.Artifact != h.file.ID || items[1].Item.LogicalBytes == nil || items[1].Item.Bytes != nil || !items[1].Item.Referenced {
		t.Fatal("deployment ownership", items)
	}
	for _, item := range items {
		raw, _ := json.Marshal(item.Item)
		for _, bad := range []string{"/srv/", "credential-", "SHA256:"} {
			if strings.Contains(string(raw), bad) {
				t.Fatal("private metadata")
			}
		}
	}
	rebound := machine.Binding
	rebound.Trusted.Fingerprint = "other"
	if len(sources(denied, machine.Binding)) != 0 || len(sources(reader, rebound)) != 0 {
		t.Fatal("unauthorized source")
	}
	s.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrDenied }
	if len(sources(reader, machine.Binding)) != 0 {
		t.Fatal("reference grant removed")
	}
}

func TestSSHMountWorkspaceBoundToRunAndGrant(t *testing.T) {
	h := newTransfers(t, "test", "delivery.build", "delivery.configure", "projects.manage")
	s := h.svc
	s.Hosts = nil
	machine, err := s.Freeze(h.actor, nil, access.Subject{}, "remote")
	if err != nil {
		t.Fatal(err)
	}
	s.Builders = []domain.Builder{{Space: h.space, Fingerprint: machine.Binding.Trusted.Fingerprint, User: "ci"}}
	p, err := s.ApplyBuild(h.actor, api.BuildApply{Profile: api.BuildProfile{
		Name: "工作区测试", ProjectID: h.file.ProjectID, Machine: h.target.Machine, Timeout: 30, Script: "printf sample",
	}})
	if err != nil {
		t.Fatal(err)
	}
	r := api.BuildResult{ID: "test-build", ProjectID: p.ProjectID, ProfileID: p.ID, ProfileRevision: p.Revision,
		NodeID: h.target.Machine.Target, RunID: "test-run", Status: "running"}
	save := func(root string) {
		t.Helper()
		stamp := sha256.Sum256([]byte(root))
		raw, err := json.Marshal(struct {
			api.BuildResult
			Stamp string `json:"workspaceStamp"`
		}{r, hex.EncodeToString(stamp[:])})
		if err != nil {
			t.Fatal(err)
		}
		err = h.db.Write(h.actor, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result) VALUES(?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET result=excluded.result`, h.space, p.ProjectID, r.ID, 1, r.Status, raw)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	save("/tmp")
	sources := func(ctx context.Context) []contract.MountSource {
		t.Helper()
		var got contract.MountSources
		err := s.Run(ctx, "ssh.mount_attribution", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			var err error
			got, err = s.MountSources(ctx, tx, a, machine.Binding)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return got.Objects
	}
	if temp := sources(h.actor); len(temp) != 1 || temp[0].Item.State != "temporary" || len(temp[0].Paths) != 0 {
		t.Fatal(temp)
	}
	if _, err = s.SaveExecutionSettings(h.actor, api.DeliveryRuntimeChange{ProjectID: p.ProjectID, Values: api.DeliveryOptions{WorkspaceRoot: "~/work"}}); err != nil {
		t.Fatal(err)
	}
	if old := sources(h.actor); len(old) != 1 || old[0].Item.State != "unverified" || len(old[0].Paths) > 0 {
		t.Fatal("changed root guessed", old)
	}
	save("~/work")
	items := sources(h.actor)
	if len(items) != 1 || items[0].WorkspaceRun != r.RunID || items[0].Item.BuildID != r.ID ||
		len(items[0].Paths) != 1 || items[0].Paths[0] != "~/work/"+p.ProjectID {
		t.Fatal(items)
	}
	_, reader, _ := h.operator(t, "noworkspace", "projects.read", "delivery.read", "delivery.artifacts")
	if len(sources(reader)) != 0 {
		t.Fatal("workspace leaked to artifact reader")
	}
}

func TestSSHMountFreshEvidenceAndRecheck(t *testing.T) {
	var scan, remove, revoked atomic.Bool
	var calls atomic.Int32
	addr, password, pin := systemHost(t, func(ch ssh.NewChannel) {
		if !scan.Load() {
			historyFixture("6.8")(ch)
			return
		}
		stream, reqs, err := ch.Accept()
		if err != nil {
			return
		}
		defer stream.Close()
		req := <-reqs
		var exec struct{ Command string }
		if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &exec) != nil || !strings.Contains(exec.Command, "matrestra-mount-v1") || strings.Contains(exec.Command, "private-slot") || req.Reply(true, nil) != nil {
			return
		}
		calls.Add(1)
		_, _ = io.WriteString(stream, "matrestra-mount-v1\n")
		raw, err := io.ReadAll(io.LimitReader(stream, 65537))
		if err != nil || !strings.Contains(string(raw), `"paths":["/srv/private-slot"]`) || !strings.Contains(string(raw), `"identity":"2 8:2"`) || !strings.Contains(string(raw), `"total":204800`) {
			return
		}
		if remove.Load() {
			revoked.Store(true)
		}
		_, _ = io.WriteString(stream, `{"boot":"9d629f29-86e1-4d66-a42c-ed730a1e8546","identity":"2 8:2","total":204800,"used":122880,"rows":[{"state":"measured","bytes":98304}]}`)
		_, _ = stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	})
	a := setupSSHFeatures(t, addr, "operator", password, nil, "ssh.collect", "ssh.use")
	a.observe(t, pin)
	a.applySSH(t, api.SSHChange{Action: "trust", Identity: a.binding.Observed})
	a.probe(t, "connected")
	ref := a.binding.SSHRef
	sample, err := a.svc.Collect(a.actor, ref)
	if err != nil || sample.SampledAt <= 0 {
		t.Fatal("sample", err)
	}
	scan.Store(true)
	in := api.SSHMountQuery{Target: ref, Mount: "/srv", SampledAt: sample.SampledAt}
	if v, err := a.svc.MountAttribution(a.actor, in); err != nil || v.Status != "unknown" || v.UsedBytes != nil || calls.Load() != 0 {
		t.Fatal("optional modules", v, err)
	}
	a.svc.MountProjects = func(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding) (contract.MountSources, error) {
		if revoked.Load() {
			return contract.MountSources{}, nil
		}
		return contract.MountSources{Objects: []contract.MountSource{{Item: api.SSHMountObject{Kind: "deployment", Name: "visible"}, Paths: []string{"/srv/private-slot"}}}}, nil
	}
	invalid := in
	invalid.Mount = "/etc"
	if v, err := a.svc.MountAttribution(a.actor, invalid); err != nil || v.Status != "unknown" || calls.Load() != 0 {
		t.Fatal("arbitrary path", v, err)
	}
	invalid.Mount = "/srv/../etc"
	if _, err := a.svc.MountAttribution(a.actor, invalid); !errors.Is(err, access.ErrInvalid) {
		t.Fatal(err)
	}
	out, err := a.svc.MountAttribution(a.actor, in)
	if err != nil || out.Status != "ready" || out.AttributedBytes == nil || *out.AttributedBytes != 98304 || *out.UnattributedBytes != 24576 || calls.Load() != 1 {
		t.Fatal(out, err)
	}
	remove.Store(true)
	if v, err := a.svc.MountAttribution(a.actor, in); err == nil || len(v.Items) > 0 || calls.Load() != 2 {
		t.Fatal("stale result", v, err)
	}
	a.now = a.now.Add(6 * time.Minute)
	if _, err := a.svc.MountAttribution(a.actor, in); !errors.Is(err, access.ErrConflict) || calls.Load() != 2 {
		t.Fatal("expired sample", err)
	}
}
