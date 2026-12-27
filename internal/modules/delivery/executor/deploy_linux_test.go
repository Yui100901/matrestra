package executor

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/wire"
	"github.com/Yui100901/matrestra/internal/platform/target"
	"golang.org/x/sys/unix"
)

type inject func([]byte) (int, error)

func (f inject) Read(p []byte) (int, error) { return f(p) }

func attempt(root string) wire.Transfer {
	id := strings.Repeat("B", 26)
	return wire.Transfer{Action: "stage", Root: root, ID: id, Service: "demo", Before: api.DeployBaseline{Platform: platform}, Expected: api.DeployBaseline{Platform: platform, Slot: id, Kind: "file", Digest: fmt.Sprintf("%x", sha256.Sum256([]byte("next")))}}
}
func payload() *bytes.Buffer {
	var stream bytes.Buffer
	_ = (domain.Content{Files: []domain.File{{Data: []byte("next")}}}).Encode(&stream)
	return &stream
}
func step(t *testing.T, r wire.Transfer, action, want string, in io.Reader) wire.Receipt {
	t.Helper()
	r.Action = action
	got, err := perform(r, in)
	if err != nil || got.State != want {
		t.Fatal(action, got, err)
	}
	return got
}
func TestStageWriteFailureAndLink(t *testing.T) {
	for _, kind := range []string{"space", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			r := attempt(t.TempDir())
			slot := filepath.Join(r.Root, r.Service, "versions", r.ID)
			data := payload().Bytes()
			tail := inject(func(p []byte) (int, error) {
				incoming := filepath.Join(slot, ".incoming")
				if body, err := os.ReadFile(incoming); err != nil || string(body) != "next" {
					t.Fatal("not yet written", err)
				}
				if kind == "space" {
					return 0, unix.ENOSPC
				}
				if err := os.Link(incoming, filepath.Join(slot, "link")); err != nil {
					t.Fatal(err)
				}
				return 0, io.EOF
			})
			source := io.MultiReader(bytes.NewReader(data[:len(data)-1]), tail, bytes.NewReader(data[len(data)-1:]))
			got := step(t, r, "stage", "aborted", source)
			if got.Actual != r.Before || kind == "space" && got.Reason != "target_full" {
				t.Fatal(got)
			}
			for _, name := range []string{".incoming", "payload"} {
				if _, err := os.Lstat(filepath.Join(slot, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("retained", name, err)
				}
			}
			step(t, r, "activate", "aborted", nil)
			if got := step(t, r, "inspect", "observed", nil); got.Actual != r.Before {
				t.Fatal("changed active")
			}
		})
	}
}

func TestLateReceipts(t *testing.T) {
	r := attempt(t.TempDir())
	step(t, r, "reconcile", "aborted", nil)
	if _, err := perform(r, payload()); !errors.Is(err, unix.EEXIST) {
		t.Fatal("overwrote fence", err)
	}
	step(t, r, "activate", "aborted", nil)
	r = attempt(t.TempDir())
	step(t, r, "stage", "staged", payload())
	step(t, r, "reconcile", "aborted", nil)
	step(t, r, "activate", "aborted", nil)
	r = attempt(t.TempDir())
	step(t, r, "stage", "staged", payload())
	r.Probe = "/bin/false"
	step(t, r, "activate", "unhealthy", nil)
	step(t, r, "reconcile", "unchecked", nil)
	step(t, r, "activate", "drift", nil)
}

func TestExistingLayoutAndFencing(t *testing.T) {
	root := t.TempDir()
	id := strings.Repeat("A", 26)
	service := filepath.Join(root, "demo")
	previous := filepath.Join(service, "versions", id)
	if err := os.MkdirAll(previous, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(previous, "payload"), []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("versions/"+id+"/payload", filepath.Join(service, "current")); err != nil {
		t.Fatal(err)
	}
	r := attempt(root)
	old := step(t, r, "inspect", "observed", nil).Actual
	if old.Slot != id || old.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte("old"))) || !old.Executable {
		t.Fatal(old)
	}
	step(t, r, "stage", "drift", payload())
	r.Before = old
	dir, err := target.Root(service)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err = unix.Flock(dir.FD(), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if _, err = perform(r, payload()); !errors.Is(err, unix.EWOULDBLOCK) {
		t.Fatal("ignored lock", err)
	}
	if err = unix.Flock(dir.FD(), unix.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	step(t, r, "stage", "staged", payload())
	if err = os.WriteFile(filepath.Join(previous, "payload"), []byte("drift"), 0700); err != nil {
		t.Fatal(err)
	}
	step(t, r, "activate", "drift", nil)
	if err = os.WriteFile(filepath.Join(previous, "payload"), []byte("old"), 0700); err != nil {
		t.Fatal(err)
	}
	step(t, r, "activate", "healthy", nil)
	step(t, r, "reconcile", "healthy", nil)
}
