package app

import (
	"bufio"
	"context"
	"database/sql"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
	"golang.org/x/crypto/ssh"
)

var systemName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,100}\.service$`)

// Values are sent on stdin after the channel has passed a second live check.
var systemTool = remote.Script{Ready: "matrestra-units-v1", Source: `
command -v systemctl >/dev/null || unavailable
echo matrestra-units-v1
IFS= read -r action
IFS= read -r unit
export LC_ALL=C SYSTEMD_COLORS=0 SYSTEMD_PAGER=cat
case "$action" in
 list) exec timeout 12 systemctl list-units --type=service --all --plain --full --no-pager --no-legend ;;
 start|stop|restart)
  case "$unit" in -*|*[!a-zA-Z0-9_.@-]*) exit 2 ;; *.service) ;; *) exit 2 ;; esac
  exec timeout 20 systemctl --no-ask-password --no-pager "$action" -- "$unit" ;;
 *) exit 2 ;;
esac
`}

func readUnits(r io.Reader) ([]api.SystemUnit, error) {
	out := []api.SystemUnit{}
	scan := bufio.NewScanner(io.LimitReader(r, 2<<20))
	for scan.Scan() {
		f := strings.Fields(scan.Text())
		if len(f) < 4 || !systemName.MatchString(f[0]) {
			continue
		}
		if len(out) >= 4096 {
			return nil, access.ErrLimit
		}
		out = append(out, api.SystemUnit{Unit: f[0], Active: f[2], Sub: f[3], Description: sanitize.Redact(strings.Join(f[4:], " "))})
	}
	return out, scan.Err()
}

type unitPlan struct {
	Command api.UnitCommand
	Host    contract.Target
}

func (s *Service) unitGuard(ctx context.Context, tx *sql.Tx, a access.Subject, p unitPlan, control bool) error {
	t, err := s.Freeze(ctx, tx, a, p.Command.NodeID)
	if err != nil {
		return err
	}
	if t != p.Host {
		return access.ErrConflict
	}
	if ref := p.Command.Location; ref != nil {
		if s.CheckLocation == nil || ref.Name != p.Command.Unit || t.Binding.NodeID != p.Command.NodeID {
			return access.ErrDenied
		}
		if err := s.CheckLocation(ctx, tx, a, *ref, "journal", p.Command.NodeID); err != nil {
			return err
		}
	}
	scope := nodes.Scope(api.Node{ID: t.Binding.NodeID, Kind: "server"})
	if err = s.Background(ctx, tx, a, "ssh.collect", scope); err != nil {
		return err
	}
	if err = s.BackgroundSpace(ctx, tx, a, "vault.use"); err != nil {
		return err
	}
	if control {
		if err = s.Background(ctx, tx, a, "ssh.services", scope); err != nil {
			return err
		}
		return hostpolicy.CheckOperation(ctx, tx, s.Protected, t.Binding.Trusted.Fingerprint, "restart")
	}
	return nil
}

func (s *Service) runUnit(ctx context.Context, a access.Subject, p unitPlan) (api.SystemUnits, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out api.SystemUnits
	list := p.Command.Action == "list"
	guard := func(ctx context.Context, tx *sql.Tx) error { return s.unitGuard(ctx, tx, a, p, !list) }
	err := s.Connect(ctx, a, p.Host, guard, func(c *ssh.Client) error {
		session := remote.Session{Client: c, Recheck: func() error { return s.Bus.DB.Write(ctx, guard) }}
		code, err := systemTool.Run(session, p.Command.Action+"\n"+p.Command.Unit+"\n", io.Discard, func(r io.Reader) error {
			var e error
			out.Items, e = readUnits(r)
			return e
		})
		if err != nil || code != 0 {
			return access.ErrConflict
		}
		return nil
	})
	if err != nil {
		return api.SystemUnits{}, err
	}
	if list {
		err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			out.CanControl = s.unitGuard(ctx, tx, a, p, true) == nil
			return guard(ctx, tx)
		})
	}
	return out, err
}
func (s *Service) ServiceList(ctx context.Context, in api.NodeRef) (api.SystemUnits, error) {
	var a access.Subject
	p := unitPlan{Command: api.UnitCommand{NodeID: in.ID, Action: "list"}}
	err := s.Run(ctx, "ssh.services.list", "", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		a = actor
		var err error
		p.Host, err = s.Freeze(ctx, tx, a, in.ID)
		if err != nil {
			return err
		}
		return s.unitGuard(ctx, tx, a, p, false)
	})
	if err != nil {
		return api.SystemUnits{}, err
	}
	return s.runUnit(ctx, a, p)
}
func (s *Service) prepareUnit(ctx context.Context, tx *sql.Tx, a access.Subject, v api.UnitCommand) (unitPlan, error) {
	if !systemName.MatchString(v.Unit) || (v.Action != "start" && v.Action != "stop" && v.Action != "restart") {
		return unitPlan{}, access.ErrInvalid
	}
	t, err := s.Freeze(ctx, tx, a, v.NodeID)
	if err != nil {
		return unitPlan{}, err
	}
	p := unitPlan{Command: v, Host: t}
	return p, s.unitGuard(ctx, tx, a, p, true)
}
func (s *Service) ServiceReview(ctx context.Context, in api.UnitCommand) (api.Ticket, error) {
	return s.Acknowledge(ctx, "ssh.services.control", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.prepareUnit(ctx, tx, a, in)
	})
}
func (s *Service) ServiceControl(ctx context.Context, in api.UnitApply) (api.Done, error) {
	var a access.Subject
	var p unitPlan
	err := s.Run(ctx, "ssh.services.control", "", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		a = actor
		var err error
		p, err = s.prepareUnit(ctx, tx, a, in.Command)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "ssh.services.control", p); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ssh.services."+in.Command.Action+".requested", in.Command.NodeID)
	})
	if err != nil {
		return api.Done{}, err
	}
	_, err = s.runUnit(ctx, a, p)
	return api.Done{OK: err == nil}, err
}
