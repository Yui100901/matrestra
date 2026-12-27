package executor

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

var slotPattern = regexp.MustCompile("^[A-Z2-7]{26}$")

func inspect(dir target.Dir, id, leaf string) (api.DeployBaseline, error) {
	st, err := dir.StatAt(leaf)
	if err != nil {
		return api.DeployBaseline{}, err
	}
	kind := "file"
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		kind = "directory"
	}
	m, err := scan(dir, leaf, kind, nil)
	m.Slot, m.Platform = id, platform
	return m, err
}

func baseline(service target.Dir) (api.DeployBaseline, error) {
	var buf [128]byte
	n, err := unix.Readlinkat(service.FD(), "current", buf[:])
	if errors.Is(err, os.ErrNotExist) {
		return api.DeployBaseline{Platform: platform}, nil
	}
	if err != nil {
		return api.DeployBaseline{}, err
	}
	parts := strings.Split(string(buf[:n]), "/")
	if len(parts) != 3 || parts[0] != "versions" || !slotPattern.MatchString(parts[1]) || parts[2] != "payload" {
		return api.DeployBaseline{}, target.ErrUnsafe
	}
	d, err := service.Walk(parts[:2], false)
	if err != nil {
		return api.DeployBaseline{}, err
	}
	defer d.Close()
	return inspect(d, parts[1], "payload")
}

func check(r wire.Transfer) bool {
	if r.Probe == "" {
		return true
	}
	cmd := exec.Command(r.Probe, path.Join(r.Root, r.Service, "current"))
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin", "MATRESTRA_ENV_FILE=" + path.Join(r.Root, r.Service, "versions", r.ID, ".env")}
	code, timeout, err := target.Run(cmd, 20*time.Second)
	return err == nil && !timeout && code == 0
}

func environmentMatches(dir target.Dir, r wire.Transfer) bool {
	data, err := dir.ReadFile(".env", r.EnvironmentSize)
	return err == nil && int64(len(data)) == r.EnvironmentSize && domain.EnvironmentDigest(data) == r.EnvironmentDigest
}

func activate(service, dir target.Dir, r wire.Transfer, active api.DeployBaseline) (wire.Receipt, error) {
	staged, err := inspect(dir, r.ID, "payload")
	if err != nil {
		return wire.Receipt{}, err
	}
	if staged != r.Expected || !environmentMatches(dir, r) {
		return wire.Receipt{State: "mismatch", Actual: active}, nil
	}
	current, err := baseline(service)
	if err != nil {
		return wire.Receipt{}, err
	}
	if current != active {
		return wire.Receipt{State: "drift", Actual: current}, nil
	}
	pending := ".switch-" + r.ID
	if err = unix.Symlinkat("versions/"+r.ID+"/payload", service.FD(), pending); err != nil {
		return wire.Receipt{}, err
	}
	if err = unix.Renameat(service.FD(), pending, service.FD(), "current"); err != nil {
		_ = unix.Unlinkat(service.FD(), pending, 0)
		return wire.Receipt{}, err
	}
	if err = service.Sync(); err != nil {
		return wire.Receipt{}, err
	}
	observed, err := baseline(service)
	if err != nil {
		return wire.Receipt{}, err
	}
	if observed != r.Expected {
		return wire.Receipt{State: "mismatch", Actual: observed}, nil
	}
	state := "unhealthy"
	if check(r) {
		state = "healthy"
	}
	current, err = baseline(service)
	if err != nil {
		return wire.Receipt{}, err
	}
	if current != observed || !environmentMatches(dir, r) {
		return wire.Receipt{State: "mismatch", Actual: current}, nil
	}
	if err = marker(dir, state); err != nil {
		return wire.Receipt{}, err
	}
	return wire.Receipt{State: state, Actual: observed}, nil
}

func subdir(root target.Dir, name string, create bool) (target.Dir, error) {
	if create {
		if err := root.Mkdir(name); err != nil && !errors.Is(err, unix.EEXIST) {
			return target.Dir{}, err
		}
	}
	return root.Walk([]string{name}, false)
}

func perform(r wire.Transfer, source io.Reader) (wire.Receipt, error) {
	var empty wire.Receipt
	if !domain.Alias(r.Service) || !slotPattern.MatchString(r.ID) || !strings.HasPrefix(r.Root, "/") || !domain.Relative(r.Root[1:]) || r.Probe != "" && !path.IsAbs(r.Probe) {
		return empty, target.ErrUnsafe
	}
	switch r.Action {
	case "inspect", "stage", "activate", "reconcile":
	default:
		return empty, target.ErrUnsafe
	}
	if r.Action != "inspect" && r.Expected.Slot != r.ID {
		return empty, target.ErrUnsafe
	}
	root, err := target.Root(r.Root)
	if err != nil {
		return empty, err
	}
	defer root.Close()
	create := r.Action == "stage" || r.Action == "reconcile"
	service, err := subdir(root, r.Service, create)
	if r.Action == "inspect" && errors.Is(err, os.ErrNotExist) {
		return wire.Receipt{State: "observed", Actual: api.DeployBaseline{Platform: platform}}, nil
	}
	if err != nil {
		return empty, err
	}
	defer service.Close()
	// Directory inode lock coordinates aliases independently of the
	// controller's persistent, cross-workspace lock.
	if err = unix.Flock(service.FD(), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return empty, err
	}
	active, err := baseline(service)
	if err != nil {
		return empty, err
	}
	result := func(state string) wire.Receipt { return wire.Receipt{State: state, Actual: active} }
	if r.Action == "inspect" {
		return result("observed"), nil
	}
	if active != r.Before && r.Action != "reconcile" || r.Expected.Platform != platform {
		return result("drift"), nil
	}
	versions, err := subdir(service, "versions", create)
	if err != nil {
		return empty, err
	}
	defer versions.Close()
	// A slot belongs to one attempt. Duplicate stages must never overwrite
	// the earlier receipt, payload or abort marker.
	if r.Action == "stage" {
		if err = versions.Mkdir(r.ID); err != nil {
			return empty, err
		}
	}
	dir, err := subdir(versions, r.ID, r.Action == "reconcile")
	if err != nil {
		return empty, err
	}
	defer dir.Close()
	_, err = dir.StatAt("aborted")
	aborted := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return empty, err
	}
	if r.Action == "reconcile" {
		if active == r.Expected {
			if !environmentMatches(dir, r) {
				return result("mismatch"), nil
			}
			if _, err = dir.StatAt("healthy"); errors.Is(err, os.ErrNotExist) {
				return result("unchecked"), nil
			}
			return result("healthy"), err
		}
		if active != r.Before {
			return result("drift"), nil
		}
		if err = discard(dir, ".incoming"); err != nil {
			return empty, err
		}
		if err = discard(dir, ".env"); err != nil {
			return empty, err
		}
		if !aborted {
			if err = marker(dir, "aborted"); err != nil {
				return empty, err
			}
		}
		return result("aborted"), nil
	}
	if aborted {
		return result("aborted"), nil
	}
	if r.Action == "stage" {
		return stage(dir, r, active, source)
	}
	return activate(service, dir, r, active)
}

func Deploy(input io.Reader, output io.Writer) error {
	in := bufio.NewReader(input)
	var r wire.Transfer
	if err := header(in, &r); err != nil {
		return err
	}
	if r.Action != "stage" && domain.EndOfStream(in) != nil {
		return target.ErrUnsafe
	}
	reply, err := perform(r, in)
	if r.Action == "stage" {
		if _, e := io.Copy(io.Discard, in); e != nil {
			return e
		}
		if err != nil {
			// An unconfirmed baseline must remain fenced until reconciliation.
			reply = wire.Receipt{State: "unknown", Reason: targetFailure(err)}
		}
	} else if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(reply)
}
