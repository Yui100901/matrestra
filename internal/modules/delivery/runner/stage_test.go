package runner

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func fixtureProduct(t *testing.T, slot string, files []domain.File, kind string) (api.DeployBaseline, []byte) {
	t.Helper()
	var data bytes.Buffer
	if err := (domain.Content{Files: files}).Encode(&data); err != nil {
		t.Fatal(err)
	}
	m, err := domain.Inspect(bytes.NewReader(data.Bytes()), kind, nil)
	if err != nil {
		t.Fatal(err)
	}
	return api.DeployBaseline{Platform: "linux/" + runtime.GOARCH, Slot: slot, Kind: kind, Digest: m.Digest, Executable: m.Executable}, data.Bytes()
}

func applyFixture(t *testing.T, r Transfer, action, state string) Receipt {
	t.Helper()
	r.Action = action
	out, err := Deploy(linuxRunner(t, tree+"\n"+deployProgram), r)
	if err != nil || out.State != state {
		t.Fatal(action, state, out, err)
	}
	return out
}

func TestSSHStageAndRollback(t *testing.T) {
	root := t.TempDir()
	prior := api.DeployBaseline{Platform: "linux/" + runtime.GOARCH}
	publish := func(slot string, files []domain.File, kind string) {
		t.Helper()
		expected, data := fixtureProduct(t, slot, files, kind)
		request := Transfer{Root: root, Service: "demo", ID: slot, Expected: expected, Before: prior, Content: bytes.NewReader(data)}
		if out := applyFixture(t, request, "stage", "staged"); out.Actual != prior {
			t.Fatal("stage changed active")
		}
		if out := applyFixture(t, request, "inspect", "observed"); out.Actual != prior {
			t.Fatal("early change")
		}
		if out := applyFixture(t, request, "activate", "healthy"); out.Actual != expected {
			t.Fatal("wrong activation")
		}
		prior = expected
	}
	first := []domain.File{{Executable: true, Data: []byte("original")}}
	publish(strings.Repeat("A", 26), first, "file")
	records := []domain.File{{Path: "a", Directory: true}, {Path: "a-1", Data: []byte("before child")}, {Path: "a/empty", Directory: true}}
	prefix := "a"
	for range 61 {
		prefix += "/directory"
		records = append(records, domain.File{Path: prefix, Directory: true})
	}
	records = append(records, domain.File{Path: prefix + "/bin", Executable: true, Data: []byte("run")})
	// Directory entries use bytewise order; "directory" precedes "empty".
	slices.SortFunc(records, func(a, b domain.File) int { return strings.Compare(a.Path, b.Path) })
	publish(strings.Repeat("B", 26), records, "directory")
	active := filepath.Join(root, "demo", "current")
	if f, err := os.Stat(filepath.Join(active, prefix, "bin")); err != nil || f.Mode()&0100 == 0 {
		t.Fatal("execute bit", err)
	}
	if f, err := os.Stat(filepath.Join(active, "a", "empty")); err != nil || !f.IsDir() {
		t.Fatal("empty directory", err)
	}
	publish(strings.Repeat("C", 26), first, "file")
	body, err := os.ReadFile(active)
	if err != nil || string(body) != "original" {
		t.Fatal("rollback", err)
	}

	for i, kind := range []string{"truncated", "corrupt", "escape", "space", "trailing", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			slot := strings.Repeat(string(rune('D'+i)), 26)
			expected, data := fixtureProduct(t, slot, []domain.File{{Data: []byte("next")}}, "file")
			switch kind {
			case "truncated":
				data = data[:len(data)-2]
			case "corrupt":
				data[len(data)-2]++
			case "trailing":
				data = append(data, 'F')
			case "escape":
				var illegal bytes.Buffer
				expected.Kind = "directory"
				_ = (domain.Entry{Path: "../../escape", Directory: true}).Header(&illegal)
				_ = domain.End(&illegal)
				data = illegal.Bytes()
			}
			r := Transfer{Root: root, Service: "demo", ID: slot, Expected: expected, Before: prior, Content: bytes.NewReader(data), Action: "stage"}
			var out Receipt
			if kind == "space" || kind == "hardlink" {
				source := tree + "\n" + deployProgram
				replace := func(needle, fault string) {
					t.Helper()
					if strings.Count(source, needle) != 1 {
						t.Fatalf("expected one injection site for %q", needle)
					}
					source = strings.Replace(source, needle, fault, 1)
				}
				if kind == "space" {
					// Fail after a payload write. The marker writer also calls
					// dst.write(data) but does not run during a successful stage.
					replace("dst.write(data)\n            size -= len(data)", "dst.write(data)\n            raise OSError(errno.ENOSPC, 'full')")
				} else {
					replace("if inspect_slot(directory, slot, \".incoming\")", "os.link('.incoming', 'link', src_dir_fd=directory, dst_dir_fd=directory)\n            if inspect_slot(directory, slot, \".incoming\")")
				}
				cmd := exec.CommandContext(t.Context(), "python3", "-I", "-c", source)
				header, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				cmd.Stdin = io.MultiReader(bytes.NewReader(append(header, '\n')), r.Content)
				raw, err := cmd.CombinedOutput()
				if err != nil || json.Unmarshal(raw, &out) != nil || out.State != "aborted" || kind == "space" && out.Reason != "target_full" {
					t.Fatal(string(raw), err)
				}
			} else {
				out = applyFixture(t, r, "stage", "aborted")
			}
			if out.Actual != prior {
				t.Fatal("changed baseline")
			}
			for _, name := range []string{"payload", ".incoming"} {
				if _, err := os.Lstat(filepath.Join(root, "demo", "versions", slot, name)); !os.IsNotExist(err) {
					t.Fatal("partial retained", name, err)
				}
			}
			if out := applyFixture(t, r, "activate", "aborted"); out.Actual != prior {
				t.Fatal("late activation")
			}
			body, err := os.ReadFile(active)
			if err != nil || string(body) != "original" {
				t.Fatal("active damaged", err)
			}
		})
	}
}

func TestLargeSSHStage(t *testing.T) {
	const n = (65 << 20) + 1
	h := sha256.New()
	if _, err := io.CopyN(h, repeatSource{}, n); err != nil {
		t.Fatal(err)
	}
	var header bytes.Buffer
	if err := (domain.Entry{Size: n, Executable: true}).Header(&header); err != nil {
		t.Fatal(err)
	}
	r := Transfer{Root: t.TempDir(), Service: "demo", ID: strings.Repeat("G", 26)}
	r.Before.Platform = "linux/" + runtime.GOARCH
	r.Expected = api.DeployBaseline{Platform: r.Before.Platform, Slot: r.ID, Kind: "file", Executable: true, Digest: fmt.Sprintf("%x", h.Sum(nil))}
	r.Content = io.MultiReader(&header, io.LimitReader(repeatSource{}, n), strings.NewReader("E"))
	applyFixture(t, r, "stage", "staged")
	applyFixture(t, r, "activate", "healthy")
	if out := applyFixture(t, r, "inspect", "observed"); out.Actual != r.Expected {
		t.Fatal("wrong deployed identity")
	}
}
