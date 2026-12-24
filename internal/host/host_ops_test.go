//go:build complete

package host

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	"github.com/Yui100901/matrestra/internal/modules/ops"
	opsrunner "github.com/Yui100901/matrestra/internal/modules/ops/runner"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (r *sshLab) helper(program string, request, result any) error {
	var actor access.Subject
	var target contract.Target
	err := r.svc.Run(r.actor, "ssh.fixture", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		actor = a
		var err error
		target, err = r.svc.Freeze(ctx, tx, a, r.binding.NodeID)
		return err
	})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.actor, 10*time.Second)
	defer cancel()
	return r.svc.Connect(ctx, actor, target, func(ctx context.Context, tx *sql.Tx) error {
		return r.svc.Background(ctx, tx, actor, "ssh.use", api.Scope{Project: "inventory", Environment: "server", Node: r.binding.NodeID, Object: r.binding.NodeID})
	}, func(client *ssh.Client) error { return remote.Python(client, program, request, result) })
}

func TestOptInHostOps(t *testing.T) {
	addr := os.Getenv("MATRESTRA_TEST_SSH_ADDRESS")
	if addr == "" || os.Getenv("MATRESTRA_TEST_SSH_OPS") != "1" {
		t.Skip("requires a disposable SSH file fixture")
	}
	r := setupSSHFeatures(t, addr, os.Getenv("MATRESTRA_TEST_SSH_USER"), os.Getenv("MATRESTRA_TEST_SSH_PASSWORD"), []module.Bundle{services.Bundle, logs.Bundle, ops.Bundle}, "ssh.use", "ops.read", "ops.command", "ops.file_read", "ops.file_write")
	r.observe(t, os.Getenv("MATRESTRA_TEST_SSH_PIN"))
	r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})
	const script = `import os, json, sys, tempfile, re
root,action=json.load(sys.stdin)
if action=="init":
    root=tempfile.mkdtemp(dir="/tmp",prefix="matrestra-ops-")
if not re.fullmatch(r"/tmp/matrestra-ops-[a-z0-9_]+",root) or os.path.realpath(root)!=root:
    raise ValueError()
if action=="init":
    os.symlink("/dev/null",root+"/link")
if action=="edit":
    with open(root+"/demo.txt","w") as f:
        f.write("external")
if action=="remove":
    for name in ("demo.txt","link"):
        item=root+"/"+name
        if os.path.lexists(item):
            os.unlink(item)
    os.rmdir(root)
print(json.dumps(root))`
	var root string
	fixture := func(action string) error { return r.helper(script, []string{root, action}, &root) }
	if err := fixture("init"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := fixture("remove"); err != nil {
			t.Error(err)
		}
	}()
	c, err := opsrunner.New(root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	s, err := opsService(t.Context(), r.runtime(), startup{master: r.key}, c)
	if err != nil {
		t.Fatal(err)
	}
	w := work.NewWorker(r.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	request := api.OpsDefinition{Name: "临时验证", Nodes: []string{r.binding.NodeID}, Batches: []int{1}, Threshold: 1, Kind: "command", Command: "kernel"}
	run := func(edit bool) api.OpsResult {
		t.Helper()
		id := applyOps(t, s, r.actor, api.OpsChange{Action: "run", Definition: request}).RunID
		if edit {
			if err := fixture("edit"); err != nil {
				t.Fatal(err)
			}
		}
		w.Cycle(t.Context())
		d, err := s.Detail(r.actor, api.OpsRef{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		return d.Results[0]
	}
	if v := run(false); v.Status != "success" || !strings.Contains(v.Output, "Linux") {
		t.Fatal("fixed argv", v.Status)
	}
	request.Kind, request.Command, request.Path, request.Content = "write", "", "demo.txt", "value=1\n"
	written := run(false)
	if written.Status != "success" || written.Before != "missing" || len(written.After) != 64 {
		t.Fatal("write", written.Status)
	}
	request.Kind, request.Content, request.Baseline = "read", "", written.After
	if v := run(false); v.Status != "success" || v.Output != "value=1\n" || v.Changed {
		t.Fatal("read", v.Status)
	}
	request.Kind, request.Content = "write", "value=2\n"
	if v := run(true); v.Status != "blocked" {
		t.Fatal("ignored drift", v.Status)
	}
	request.Kind, request.Content = "read", ""
	if v := run(false); v.Status != "success" || v.Output != "external" || !v.Changed {
		t.Fatal("baseline", v.Status)
	}
	request.Path = "link"
	if _, err := s.Preview(r.actor, api.OpsChange{Action: "run", Definition: request}); err == nil {
		t.Fatal("accepted symlink")
	}
}
