// Package target contains the small Linux primitives shared by the static
// executors. These operations never follow symlinks, even inside a valid root.
package target

import (
	"errors"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

var ErrUnsafe = errors.New("invalid target path or file")

// Directory operations are relative to a live descriptor. Resolve even very
// long paths one component at a time with a constant number of open FDs.
type Dir struct{ *os.File }

func (d Dir) FD() int { return int(d.Fd()) }

func component(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

func Root(path string) (Dir, error) {
	if !strings.HasPrefix(path, "/") {
		return Dir{}, ErrUnsafe
	}
	f, err := os.Open("/")
	if err != nil {
		return Dir{}, err
	}
	defer f.Close()
	var parts []string
	if path != "/" {
		parts = strings.Split(path[1:], "/")
	}
	return (Dir{f}).Walk(parts, false)
}

func (d Dir) Mkdir(name string) error {
	if !component(name) {
		return ErrUnsafe
	}
	if err := unix.Mkdirat(d.FD(), name, 0700); err != nil {
		return err
	}
	return d.Sync()
}

func (d Dir) Walk(parts []string, create bool) (Dir, error) {
	fd, err := unix.Openat(d.FD(), ".", unix.O_DIRECTORY|unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		return Dir{}, err
	}
	cur := Dir{os.NewFile(uintptr(fd), ".")}
	for _, p := range parts {
		if !component(p) {
			cur.Close()
			return Dir{}, ErrUnsafe
		}
		if create {
			if err := unix.Mkdirat(cur.FD(), p, 0700); err != nil && !errors.Is(err, unix.EEXIST) {
				cur.Close()
				return Dir{}, err
			}
		}
		next, err := unix.Openat(cur.FD(), p, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		cur.Close()
		if err != nil {
			return Dir{}, err
		}
		cur = Dir{os.NewFile(uintptr(next), p)}
	}
	return cur, nil
}

func (d Dir) StatAt(name string) (unix.Stat_t, error) {
	var info unix.Stat_t
	if !component(name) {
		return info, ErrUnsafe
	}
	err := unix.Fstatat(d.FD(), name, &info, unix.AT_SYMLINK_NOFOLLOW)
	return info, err
}

func Stat(f *os.File) (unix.Stat_t, error) {
	var st unix.Stat_t
	// Use the same stat ABI for both sides of the identity check. Some
	// Linux compatibility layers (notably s390x user-mode emulation)
	// omit ctime nanoseconds in fstat but preserve them in fstatat.
	err := unix.Fstatat(int(f.Fd()), "", &st, unix.AT_EMPTY_PATH)
	return st, err
}

func Same(a, b unix.Stat_t) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino && a.Ctim == b.Ctim && a.Mode == b.Mode && a.Nlink == b.Nlink && a.Size == b.Size
}

// Open only directories and single-link regular files. Check both before and
// after open to reject replacement and avoid opening a named pipe for blocking IO.
func (d Dir) Open(name string) (*os.File, unix.Stat_t, error) {
	return d.open(name, false)
}

// OpenLog allows the size and timestamps of a live file to advance between
// stat and open. It still requires the same single-link regular inode.
func (d Dir) OpenLog(name string) (*os.File, unix.Stat_t, error) {
	return d.open(name, true)
}

func (d Dir) open(name string, log bool) (*os.File, unix.Stat_t, error) {
	st, err := d.StatAt(name)
	if err != nil {
		return nil, st, err
	}
	flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFDIR:
		if log {
			return nil, st, ErrUnsafe
		}
		flags |= unix.O_DIRECTORY
	case unix.S_IFREG:
		if st.Nlink != 1 {
			return nil, st, ErrUnsafe
		}
	default:
		return nil, st, ErrUnsafe
	}
	fd, err := unix.Openat(d.FD(), name, flags, 0)
	if err != nil {
		return nil, st, err
	}
	f := os.NewFile(uintptr(fd), name)
	actual, err := Stat(f)
	if log {
		st.Size, st.Ctim = actual.Size, actual.Ctim
	}
	if err != nil || !Same(st, actual) {
		f.Close()
		return nil, st, ErrUnsafe
	}
	return f, st, nil
}

func (d Dir) ReadFile(name string, limit int64) ([]byte, error) {
	f, st, err := d.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size > limit {
		return nil, ErrUnsafe
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	after, err := Stat(f)
	if err != nil || !Same(st, after) || int64(len(b)) != st.Size {
		return nil, ErrUnsafe
	}
	return b, nil
}

// Write creates a new private file. Publishable content and its parent must
// be durable before any version marker can be written.
func (d Dir) Write(name string, r io.Reader, size int64, executable, durable bool) error {
	if !component(name) || size < 0 {
		return ErrUnsafe
	}
	mode := uint32(0600)
	if executable {
		mode = 0700
	}
	fd, err := unix.Openat(d.FD(), name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, mode)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), name)
	_, err = io.CopyN(f, r, size)
	if err == nil && durable {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil && durable {
		err = d.Sync()
	}
	return err
}
