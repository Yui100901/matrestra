package executor

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

var workspacePart = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)

// Each invocation, including retries of the same run, gets a fresh private
// directory. A custom root can be provisioned by the SSH account. Resolve
// every component without symlinks and clean up only our own leaf.
func buildWorkspace(request wire.Build) (string, func(), error) {
	location := request.WorkspaceRoot
	if location == "" || location == "/tmp" {
		base, err := os.MkdirTemp("/tmp", "matrestra-build-")
		if err != nil {
			return "", nil, err
		}
		return base, func() { _ = os.RemoveAll(base) }, nil
	}
	project, run := request.Env["MATRESTRA_PROJECT_ID"], request.Env["MATRESTRA_RUN_ID"]
	if !domain.WorkspaceRoot(location) || !workspacePart.MatchString(project) || !workspacePart.MatchString(run) {
		return "", nil, target.ErrUnsafe
	}
	if tail, ok := strings.CutPrefix(location, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(home) || filepath.Clean(home) != home || home == "/" {
			return "", nil, target.ErrUnsafe
		}
		location = filepath.Join(home, tail)
	}
	system, err := target.Root("/")
	if err != nil {
		return "", nil, err
	}
	defer system.Close()
	parts := strings.Split(location[1:], "/")
	parent, err := system.Walk(append(parts, project), true)
	if err != nil {
		return "", nil, err
	}
	closeOnError := true
	defer func() {
		if closeOnError {
			parent.Close()
		}
	}()
	st, err := target.Stat(parent.File)
	if err != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 {
		return "", nil, target.ErrUnsafe
	}
	pinned := "/proc/self/fd/" + strconv.Itoa(parent.FD())
	tmp, err := os.MkdirTemp(pinned, run+"-")
	if err != nil {
		return "", nil, err
	}
	leaf := filepath.Base(tmp)
	first, err := parent.StatAt(leaf)
	if err != nil {
		return "", nil, err
	}
	remove := func() {
		// The script changes size, links and timestamps. Match device and
		// inode while the verified directory descriptor is still open.
		if now, err := parent.StatAt(leaf); err == nil && first.Ino == now.Ino && first.Dev == now.Dev {
			_ = os.RemoveAll(tmp)
		}
	}
	base := filepath.Join(location, project, leaf)
	check, err := target.Root(base)
	if err != nil {
		remove()
		return "", nil, err
	}
	actual, err := target.Stat(check.File)
	if err != nil || !target.Same(first, actual) {
		remove()
		check.Close()
		return "", nil, target.ErrUnsafe
	}
	closeOnError = false
	return base, func() { remove(); check.Close(); parent.Close() }, nil
}
