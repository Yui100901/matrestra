//go:build complete

package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	docker "github.com/Yui100901/matrestra/internal/modules/containers/engine"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	logapp "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type independentFixture struct {
	control.Engine
	p              docker.Process
	uncertain      bool
	writes, checks int
}

func (f *independentFixture) Inventory(context.Context) (docker.Inventory, error) {
	return docker.Inventory{Containers: []docker.Item{{Standalone: true, ID: f.p.ID, Name: f.p.Name, State: f.p.Status, Image: f.p.Image}}}, nil
}

func (f *independentFixture) PlanStandalone(context.Context, string, string, string) (docker.Process, error) {
	return f.p, nil
}

func (f *independentFixture) Standalone(_ context.Context, p docker.Process, action, next string, lookup bool) (string, error) {
	if lookup {
		f.checks++
	} else {
		if p != f.p {
			return "", docker.ErrProcessChanged
		}
		f.writes++
		if action == "rename" {
			f.p.Name = next
		}
		if f.uncertain {
			return "", docker.ErrReply
		}
	}
	if action == "remove_container" {
		return "removed", nil
	}
	return f.p.Status, nil
}

func TestStandaloneContainerReceipts(t *testing.T) {
	h := newStagedContainerLab(t, "test", "test", services.Bundle, logs.Bundle)
	s := h.service
	s.Policies, s.Freeze = nil, h.svc.Freeze
	s.Discover = func(ctx context.Context, _ access.Subject, m remote.Target, guard control.Guard, do func(*ssh.Client) error) error {
		if err := h.db.Write(ctx, guard); err != nil {
			return err
		}
		return do(&ssh.Client{Conn: dockerProbeConn{engine: "engine-" + m.Binding.NodeID}})
	}
	id := rand.Text()
	f := &independentFixture{Engine: h.runtime, p: docker.Process{ID: strings.Repeat("a", 64), Name: "independent",
		Status: "exited", Image: domain.Sum(nil), Generation: domain.Sum([]byte("before"))}}
	old := s.Connect
	s.Connect = func(ctx context.Context, a access.Subject, v remote.Target, policy control.Policy, guard control.Guard, do func(control.Engine) error) error {
		return old(ctx, a, v, policy, guard, func(control.Engine) error { return do(f) })
	}
	grant := h.bind(t, h.user, h.create(t, "server controls", "containers.read", "containers.bind", "containers.control"), iam.Whole)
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
	in := api.ContainerPreview{Target: v.Target, Kind: "rename", ContainerID: f.p.ID, Name: "renamed", Reason: "fixture"}
	reject := func(req api.ContainerPreview) {
		t.Helper()
		if _, err := s.Preview(h.actor, req); err == nil {
			t.Fatal("accepted unsafe action")
		}
	}
	available := func(expected bool) {
		t.Helper()
		list, err := s.Inventory(h.actor, v.Target)
		if err != nil || len(list.Containers) != 1 || list.Containers[0].Standalone != expected {
			t.Fatal("independence", expected, err)
		}
	}
	propose := func() api.ContainerOperation {
		t.Helper()
		op, err := s.Preview(h.actor, in)
		if err != nil || op.Kind != in.Kind || op.ContainerID != f.p.ID || op.BeforeState != "exited" {
			t.Fatal("preview", err)
		}
		return op
	}
	record := func(op api.ContainerOperation) api.ContainerOperation {
		t.Helper()
		list, err := s.ServerDockerRecords(h.actor, api.ServerDockerQuery{ServerID: id, ID: op.ID})
		if err != nil || len(list.Items) != 1 {
			t.Fatal("record", err)
		}
		return list.Items[0]
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if err := h.db.Write(h.actor, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, query, args...)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	available(false)
	reject(in) // no source adapter cannot prove independence
	ports := &featurePorts{logs: &logapp.Service{Runtime: h.roleLab.runtime(), Providers: map[string]logapp.Adapter{}}}
	ports.shareContainerLogs(s)
	available(true)
	invalid := in
	invalid.Target = h.source
	reject(invalid)
	invalid = in
	invalid.Location = &api.RuntimeLocation{}
	reject(invalid)
	invalid = in
	invalid.Name = "../other"
	reject(invalid)
	invalid = in
	invalid.Kind = "remove_container"
	reject(invalid)
	if _, err := s.Preview(h.reviewer, in); err == nil {
		t.Fatal("read-only mutation")
	}
	setSource := func(selector string) {
		t.Helper()
		exec("DELETE FROM log_sources WHERE space_id=?", h.space)
		if selector == "" {
			return
		}
		raw, _ := json.Marshal(api.LogSource{Kind: "container", Target: v.Target.TargetID, Selector: selector})
		exec(`INSERT INTO log_sources(space_id,id,revision,kind,target,selector,source,actor,identity) VALUES(?, 'source', 1, 'container', ?, ?, ?, '{}', 'private')`,
			h.space, v.Target.TargetID, selector, raw)
	}
	for _, key := range []string{f.p.ID, "name:independent", "name:renamed"} {
		setSource(key)
		available(key == "name:renamed")
		reject(in)
	}
	setSource("")
	op := propose()
	if op.Name != in.Name || op.OriginName != f.p.Name {
		t.Fatal("missing both names")
	}
	stack, _ := json.Marshal([]docker.ComposeInstance{{ID: f.p.ID, Name: "elsewhere", Operation: "stack"}})
	exec("INSERT INTO containers_stacks VALUES(?, 'project', ?, 'other', 'deployment', 'test', 'stack', ?)", h.space, v.Engine, stack)
	available(false)
	reject(in)
	exec("DELETE FROM containers_stacks WHERE space_id=?", h.space)
	exec(`INSERT INTO containers_operations SELECT space_id,project_id,'held',revision,'success',created_at,applicant,
 json_set(CAST(snapshot AS TEXT),'$.id','held','$.kind','deploy','$.state','success','$.runId','graph') FROM containers_operations WHERE id=?`, op.ID)
	available(false)
	reject(in)
	exec("DELETE FROM containers_operations WHERE id='held'")
	h.apply(t, op, h.actor, "execute")
	available(false)
	reject(in)
	setSource("name:renamed")
	h.worker.Cycle(t.Context())
	if r := record(op); r.State != "failed" || f.writes != 0 {
		t.Fatal("new reservation after confirmation ignored", r.State)
	}
	setSource("")
	op = propose()
	h.apply(t, op, h.actor, "execute")
	f.uncertain = true
	h.worker.Cycle(t.Context())
	r := record(op)
	if r.State != "review" || f.writes != 1 {
		t.Fatal("lost receipt", r.State, r.Outcome)
	}
	in.Kind, in.Name = "remove_container", ""
	available(false)
	reject(in)
	h.apply(t, r, h.actor, "inspect")
	h.worker.Cycle(t.Context())
	if r = record(op); r.State != "success" || r.Outcome != "observed" || f.writes != 1 || f.checks != 1 {
		t.Fatal("read back rewrote target", r.State, r.Outcome)
	}
	f.uncertain = false
	op = propose()
	h.apply(t, op, h.actor, "execute")
	f.p.Generation = domain.Sum([]byte("after"))
	h.worker.Cycle(t.Context())
	if r = record(op); r.State != "failed" || r.Outcome != "process_changed" || f.writes != 1 {
		t.Fatal("stale plan", r.State, r.Outcome)
	}
	op = propose()
	h.apply(t, op, h.actor, "execute")
	h.worker.Cycle(t.Context())
	if r = record(op); r.State != "success" || r.AfterState != "removed" || f.writes != 2 {
		t.Fatal("confirmed removal", r.State, r.Outcome)
	}
	// This fixture keeps its simulated candidate available for the revocation check.
	op = propose()
	h.apply(t, op, h.actor, "execute")
	if err := h.s.Withdraw(h.admin, withdraw(grant)); err != nil {
		t.Fatal(err)
	}
	h.worker.Cycle(t.Context())
	if r = record(op); r.State != "failed" || f.writes != 2 {
		t.Fatal("revoked action reached engine")
	}
	if _, err = s.Preview(h.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked control grant", err)
	}
}
