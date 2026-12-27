//go:build complete

package host

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ai"
	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	"github.com/Yui100901/matrestra/internal/modules/ops"
	opsrunner "github.com/Yui100901/matrestra/internal/modules/ops/runner"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// Run only against a separate, explicitly supplied disposable SSH host.
func TestOptInAssistantHostDiagnostics(t *testing.T) {
	addr := os.Getenv("MATRESTRA_TEST_SSH_ADDRESS")
	if addr == "" || os.Getenv("MATRESTRA_TEST_SSH_ASSISTANT") != "1" {
		t.Skip("requires a disposable SSH diagnostics fixture")
	}
	r := setupSSHFeatures(t, addr, os.Getenv("MATRESTRA_TEST_SSH_USER"), os.Getenv("MATRESTRA_TEST_SSH_PASSWORD"),
		[]module.Bundle{services.Bundle, logs.Bundle, ops.Bundle, ai.Bundle},
		"ssh.use", "ops.read", "ops.command", "ai.use", "ai.request")
	r.observe(t, os.Getenv("MATRESTRA_TEST_SSH_PIN"))
	r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})

	policy, err := opsrunner.New("", "", false)
	if err != nil {
		t.Fatal(err)
	}
	s, err := opsService(t.Context(), r.runtime(), startup{master: r.key}, policy)
	if err != nil {
		t.Fatal(err)
	}
	w := work.NewWorker(r.bus)
	s.Register(w)
	w.OnError = func(err error) { t.Error(err) }
	c := &controlLab{roleLab: r.roleLab, owner: r.actor, Service: &assistant.Service{Runtime: r.runtime(), Commands: s}}
	_, c.manager, _ = r.operator(t, "policyowner", "ai.use", "ai.configure", "nodes.read", "ops.read")
	_, c.reviewer, _ = r.operator(t, "reviewer", "ai.use", "ai.review", "nodes.read", "ops.read")
	for _, action := range []struct{ tool, command string }{
		{"inspect_servers", "uptime"}, {"execute_command", "kernel"}, {"execute_command", "disk"},
	} {
		t.Run(action.command, func(t *testing.T) {
			c.policy = api.ControlPolicy{MemberID: r.user.ID, MemberRevision: r.user.Revision,
				Target: api.ControlTarget{Tool: action.tool, ID: r.binding.NodeID, Revision: r.binding.NodeRevision, Option: action.command}}
			c.set(t, true)
			approved := c.decide(t, c.reviewer, c.submit(t), "approve")
			item := c.decide(t, c.owner, approved, "execute")
			w.Cycle(t.Context())
			receipt, err := c.ControlReceipt(c.reviewer, api.ControlRef{ID: item.ID})
			if err != nil || receipt.RunID != item.RunID || receipt.Result != "success" {
				t.Fatal("diagnostic receipt", receipt.Result, err)
			}
			detail, err := s.Detail(c.owner, api.OpsRef{ID: receipt.RunID})
			if err != nil || detail.Definition.Command != action.command || len(detail.Results) != 1 ||
				detail.Results[0].Status != "success" || strings.TrimSpace(detail.Results[0].Output) == "" {
				t.Fatal("missing original diagnostic output", err)
			}
		})
	}
}

func TestOptInHostOps(t *testing.T) {
	addr := os.Getenv("MATRESTRA_TEST_SSH_ADDRESS")
	if addr == "" || os.Getenv("MATRESTRA_TEST_SSH_OPS") != "1" {
		t.Skip("requires a disposable SSH file fixture")
	}
	r := setupSSHFeatures(t, addr, os.Getenv("MATRESTRA_TEST_SSH_USER"), os.Getenv("MATRESTRA_TEST_SSH_PASSWORD"), []module.Bundle{services.Bundle, logs.Bundle, ops.Bundle}, "ssh.use", "ops.read", "ops.command", "ops.file_read", "ops.file_write")
	r.observe(t, os.Getenv("MATRESTRA_TEST_SSH_PIN"))
	r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})
	// Remove the exact saved-revision file too. Keep rmdir strict so any other side effects fail the test.
	script := `umask 077
IFS= read -r root
IFS= read -r action
if [ "$action" = init ]; then root=$(mktemp -d /tmp/matrestra-ops-XXXXXXXXXX); fi
case "$root" in /tmp/matrestra-ops-??????????) ;; *) exit 1 ;; esac
case "${root##*/}" in *[!a-zA-Z0-9_-]*) exit 1 ;; esac
test -d "$root" && test ! -L "$root" || exit 1
case "$action" in
    init) ln -s /dev/null "$root/link" ;;
    edit) test ! -L "$root/demo.txt"; printf external >"$root/demo.txt" ;;
    remove) rm -f "$root/demo.txt" "$root/link" "$root/.matrestra-before-` + fmt.Sprintf("%x", sha256.Sum256([]byte("demo.txt"))) + `" ; rmdir "$root" ;;
    *) exit 1 ;;
esac
printf %s "$root"`
	var root string
	fixture := func(action string) error {
		v, err := r.readFixture(script, root, action)
		if err == nil {
			root = v
		}
		return err
	}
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
