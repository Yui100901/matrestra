//go:build complete

package host

import (
	"context"
	"database/sql"
	"os"
	"path"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/app"
	"github.com/Yui100901/matrestra/internal/modules/services"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/remote"
)

// Explicit opt-in. Only creates and removes files in a new private directory.
func TestOptInHostLogs(t *testing.T) {
	addr := os.Getenv("MATRESTRA_TEST_SSH_ADDRESS")
	if addr == "" || os.Getenv("MATRESTRA_TEST_SSH_LOGS") != "1" {
		t.Skip("requires a disposable SSH log fixture")
	}
	r := setupSSHFeatures(t, addr, os.Getenv("MATRESTRA_TEST_SSH_USER"), os.Getenv("MATRESTRA_TEST_SSH_PASSWORD"), []module.Bundle{services.Bundle, logs.Bundle}, "ssh.use", "logs.read", "logs.create", "logs.collect")
	r.observe(t, os.Getenv("MATRESTRA_TEST_SSH_PIN"))
	r.applySSH(t, api.SSHChange{Action: "trust", Identity: r.binding.Observed})
	s := &stream.Service{Runtime: r.runtime(), Providers: map[string]stream.Adapter{}}
	if err := attachHostLogs(t.Context(), s, startup{master: r.key}); err != nil {
		t.Fatal(err)
	}
	test := func(kind, selector string) api.LogCursor {
		t.Helper()
		v := api.LogSource{Name: "fixture", Kind: kind, Target: r.binding.NodeID, Selector: selector, Enabled: true}
		review, err := s.Review(r.actor, api.LogReview{Source: v, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		v, err = s.Apply(r.actor, api.LogApply{Source: v, Token: review.Token})
		if err != nil {
			t.Fatal(err)
		}
		c, err := s.Open(r.actor, api.LogRequest{LogRef: v.LogRef, Position: "start"})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	journal := test("journal", "matrestra-isolated-example.service")
	if _, err := s.Poll(r.actor, journal); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(r.actor, journal); err != nil {
		t.Fatal(err)
	}
	const script = `import os, sys, json, tempfile, re
root, action = json.load(sys.stdin)
if action == "init":
    root = tempfile.mkdtemp(prefix="matrestra-log-", dir="/var/log")
if not re.fullmatch(r"/var/log/matrestra-log-[a-z0-9_]+",root) or os.path.realpath(root)!=root:
    raise ValueError()
name = os.path.join(root,"app.log")
if action == "remove":
    for entry in ("app.log","previous.log"):
        path = os.path.join(root,entry)
        if os.path.isfile(path):
            os.unlink(path)
    os.rmdir(root)
elif action == "init":
    with open(name,"x") as f:
        f.write("first\npassword=unsafe\n")
elif action in ("event1", "event2"):
    import subprocess
    subprocess.run(["systemd-run", "--quiet", "--wait", "--collect",
                    "--unit", os.path.basename(root)+".service",
                    "/usr/bin/printf", "test-"+action+"\\n"], check=True)
elif action == "rotate":
    os.rename(name,os.path.join(root,"previous.log"))
    with open(name,"x") as f:
        f.write("second\n")
elif action == "truncate":
    with open(name,"w") as f:
        f.write("ok\n")
print(json.dumps(root))`
	var root string
	fixture := func(action string) error {
		var target contract.Target
		var actor access.Subject
		err := s.Run(r.actor, "logs.test", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			actor = a
			var err error
			target, err = r.svc.Freeze(ctx, tx, a, r.binding.NodeID)
			return err
		})
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(r.actor, 8*time.Second)
		defer cancel()
		return r.svc.Connect(ctx, actor, target, func(ctx context.Context, tx *sql.Tx) error {
			return s.Background(ctx, tx, actor, "logs.collect", api.Scope{Project: "logs", Environment: "file", Node: r.binding.NodeID, Object: "fixture"})
		}, func(client *ssh.Client) error {
			return remote.Python(client, script, []string{root, action}, &root)
		})
	}
	if err := fixture("init"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := fixture("remove"); err != nil {
			t.Error("fixture cleanup", err)
		}
	}()
	active := test("journal", path.Base(root)+".service")
	for _, event := range []string{"event1", "event2"} {
		if err := fixture(event); err != nil {
			t.Fatal(err)
		}
		r.now = r.now.Add(2 * time.Second)
		p, err := s.Poll(r.actor, active)
		if err != nil || p.Gap {
			t.Fatal("journal", err)
		}
		count := 0
		for _, line := range p.Lines {
			if line.Text == "test-"+event {
				count++
			}
			if event == "event2" && line.Text == "test-event1" {
				t.Fatal("replayed")
			}
		}
		if count != 1 {
			t.Fatal("journal event", event, count, len(p.Lines))
		}
		active = p.Cursor
	}
	if err := s.Close(r.actor, active); err != nil {
		t.Fatal(err)
	}
	c := test("file", root+"/app.log")
	for _, row := range []struct{ action, notice, expected string }{{"", "", "first"}, {"rotate", "rotation", "second"}, {"truncate", "truncated", "ok"}} {
		if row.action != "" {
			if err := fixture(row.action); err != nil {
				t.Fatal(err)
			}
		}
		r.now = r.now.Add(2 * time.Second)
		p, err := s.Poll(r.actor, c)
		if err != nil || len(p.Lines) != 2 || p.Lines[0].Notice != row.notice || p.Gap != (row.notice != "") {
			t.Fatal(row.action, "unexpected batch", len(p.Lines), err)
		}
		if !strings.Contains(p.Lines[0].Text+p.Lines[1].Text, row.expected) || row.action == "" && p.Lines[1].Text != "[已脱敏]" {
			t.Fatal("fixture mismatch")
		}
		c = p.Cursor
	}
	if err := s.Close(r.actor, c); err != nil {
		t.Fatal(err)
	}
}
