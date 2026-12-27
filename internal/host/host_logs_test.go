//go:build complete

package host

import (
	"context"
	"database/sql"
	"os"
	"path"
	"strconv"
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
		review, err := s.Review(r.actor, api.LogReview{Source: v})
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
	const script = `umask 077
IFS= read -r root
IFS= read -r action
IFS= read -r journal_fixture
if [ "$action" = init ]; then root=$(mktemp -d /var/log/matrestra-log-XXXXXXXXXX); fi
case "$root" in /var/log/matrestra-log-??????????) ;; *) exit 1 ;; esac
case "${root##*/}" in *[!a-zA-Z0-9_-]*) exit 1 ;; esac
test -d "$root" && test ! -L "$root" || exit 1
name="$root/app.log"
test ! -L "$name"
case "$action" in
    init) set -C; printf 'first\npassword=unsafe\n' >"$name" ;;
    event1|event2|burst)
        unit="${root##*/}.service"
        if [ "$journal_fixture" = 1 ]; then
            # Isolated container without a service manager. Import fixed
            # records for the real journalctl to read by unit and cursor.
            /usr/local/bin/matrestra-test-journal "$unit" "$action"
        else
            systemd-run --quiet --wait --collect --unit "$unit" /usr/bin/printf "test-$action\n"
        fi ;;
    rotate) mv "$name" "$root/previous.log"; set -C; printf 'second\n' >"$name" ;;
    truncate) printf 'ok\n' >"$name" ;;
    unsafe)
        ln -s previous.log "$root/link"
        ln -s . "$root/alias"
        ln "$name" "$root/other"
        mkfifo "$root/pipe" ;;
    remove)
        rm -f "$name" "$root/previous.log" "$root/link" "$root/alias" "$root/other" "$root/pipe"
        rmdir "$root" ;;
    *) exit 1 ;;
esac
printf %s "$root"`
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
			value, err := fixtureOutput(client, script, root, action, os.Getenv("MATRESTRA_TEST_SSH_JOURNAL_FIXTURE"))
			if err == nil {
				root = value
			}
			return err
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
	if os.Getenv("MATRESTRA_TEST_SSH_JOURNAL_FIXTURE") == "1" {
		if err := fixture("burst"); err != nil {
			t.Fatal(err)
		}
		n := 0
		for range 5 {
			r.now = r.now.Add(2 * time.Second)
			page, err := s.Poll(r.actor, active)
			if err != nil || page.Gap {
				t.Fatal("journal backlog", n, err)
			}
			for _, line := range page.Lines {
				if line.Text != "test-burst-"+strconv.Itoa(n) {
					t.Fatal("missing or repeated journal row", n)
				}
				n++
			}
			active = page.Cursor
		}
		if n != 300 {
			t.Fatal("wrong number of journal rows", n)
		}
		if _, err := r.readFixture(`test ! -e "$HOME/.matrestra-executors-v1"`); err != nil {
			t.Fatal("native journal should not have downloaded an executor", err)
		}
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
	if os.Getenv("MATRESTRA_TEST_SSH_JOURNAL_FIXTURE") != "1" {
		return
	}
	if err := fixture("unsafe"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link", "alias/previous.log", "other", "pipe"} {
		cur := test("file", root+"/"+name)
		if page, err := s.Poll(r.actor, cur); err == nil || len(page.Lines) != 0 {
			t.Fatalf("accepted unsafe log %s", name)
		}
		if err := s.Close(r.actor, cur); err != nil {
			t.Fatal(err)
		}
	}
	// Each upload rotates current to previous. The same version must have
	// served every file poll without a second transfer or leftover stages.
	if _, err := r.readFixture(`set -- "$HOME"/.matrestra-executors-v1/ops-*
test "$#" = 1 && test -f "$1/current" && test ! -e "$1/previous" &&
test "$(stat -c %a "$1/current")" = 600`); err != nil {
		t.Fatal("expected one private cached file reader", err)
	}
}
