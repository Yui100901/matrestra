package remote

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise both sides of the real handshake, counting the bytes that would
// cross SSH. Only this fixed shell fixture can run. It consumes one job.
const sampleProgram = `#!/bin/sh
printf 'matrestra-v1 %s %s\n' "$1" "$2"
IFS= read -r input && [ "$input" = private-job ]
`

type cacheFixture struct {
	home, temp, arch string
}

func fixture(t *testing.T) cacheFixture {
	t.Helper()
	for _, tool := range []string{"stat", "id", "mkdir", "mv", "flock"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("optional cache tool unavailable", tool)
		}
	}
	uname, err := exec.Command("uname", "-m").Output()
	if err != nil {
		t.Fatal(err)
	}
	arch := archFor("matrestra-v2 Linux " + strings.TrimSpace(string(uname)))
	if arch == "" {
		t.Skip("unsupported architecture")
	}
	f := cacheFixture{t.TempDir(), t.TempDir(), arch}
	t.Cleanup(func() {
		if files, err := os.ReadDir(f.temp); err != nil || len(files) != 0 {
			t.Error("temporary programs remain", files, err)
		}
	})
	return f
}

func (f cacheFixture) cache(family string) string {
	return filepath.Join(f.home, ".matrestra-executors-v1", family+"-"+f.arch)
}

func (f cacheFixture) transfer(ctx context.Context, mode, program string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", Bootstrap())
	cmd.Env = []string{"TMPDIR=" + f.temp, "HOME=" + f.home}
	var sent, diag bytes.Buffer
	cmd.Stderr = &diag
	in, err := cmd.StdinPipe()
	if err != nil {
		return 0, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}
	if err = cmd.Start(); err != nil {
		return 0, err
	}
	err = testBundle(f.arch, program).start(mode, io.MultiWriter(in, &sent), bufio.NewReader(out))
	if err == nil {
		_, err = io.WriteString(in, "private-job\n")
	}
	_ = in.Close()
	if wait := cmd.Wait(); wait != nil || err != nil {
		return 0, fmt.Errorf("bootstrap: %v %v %s", err, wait, diag.String())
	}
	_, data, _ := strings.Cut(sent.String(), "\n")
	if data != "" && data != program {
		return 0, fmt.Errorf("invalid upload of %d bytes", len(data))
	}
	return len(data), nil
}

func (f cacheFixture) check(t *testing.T, mode, program string, want int) {
	t.Helper()
	if n, err := f.transfer(t.Context(), mode, program); err != nil || n != want {
		t.Fatalf("%s sent %d program bytes, want %d: %v", mode, n, want, err)
	}
}

func TestCacheVersions(t *testing.T) {
	f := fixture(t)
	v1, v2, v3 := sampleProgram+"# v1\n", sampleProgram+"# v2\n", sampleProgram+"# v3\n"
	f.check(t, "build", v1, len(v1))
	f.check(t, "deploy", v1, 0)
	f.check(t, "ops", v1, len(v1))
	f.check(t, "logs", v1, 0)
	f.check(t, "build", v2, len(v2))
	f.check(t, "build", v1, 0)
	f.check(t, "deploy", v2, 0)
	f.check(t, "build", v3, len(v3))
	files, err := os.ReadDir(f.cache("delivery"))
	if err != nil || len(files) != 2 {
		t.Fatal("unexpected cache entries", files, err)
	}
	for _, name := range []string{"current", "previous"} {
		p := filepath.Join(f.cache("delivery"), name)
		data, err := os.ReadFile(p)
		st, statErr := os.Stat(p)
		want := v3
		if name == "previous" {
			want = v2
		}
		if err != nil || statErr != nil || string(data) != want || st.Mode() != 0600 {
			t.Fatal("cache should contain only private program bytes", name)
		}
	}
	f.check(t, "deploy", v1, len(v1))
	other := fixture(t)
	other.check(t, "ops", v1, len(v1))
}

func TestCacheConcurrentColdStart(t *testing.T) {
	f := fixture(t)
	const readers = 10
	type result struct {
		n   int
		err error
	}
	done := make(chan result, readers)
	for range readers {
		go func() {
			n, err := f.transfer(t.Context(), "ops", sampleProgram)
			done <- result{n, err}
		}()
	}
	total := 0
	for range readers {
		got := <-done
		if got.err != nil {
			t.Error(got.err)
		}
		total += got.n
	}
	if total != len(sampleProgram) {
		t.Fatalf("sent %d program bytes for %d jobs", total, readers)
	}
}

func TestCacheRepair(t *testing.T) {
	f := fixture(t)
	f.check(t, "logs", sampleProgram, len(sampleProgram))
	name := filepath.Join(f.cache("ops"), "current")
	if err := os.WriteFile(name, bytes.Repeat([]byte("!"), len(sampleProgram)), 0600); err != nil {
		t.Fatal(err)
	}
	f.check(t, "ops", sampleProgram, len(sampleProgram))
	f.check(t, "ops", sampleProgram, 0)
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	f.check(t, "logs", sampleProgram, len(sampleProgram))
}

func TestCacheRejectsUnsafePaths(t *testing.T) {
	for _, tc := range []string{"public home", "public cache", "symlink directory", "symlink slot", "hard link", "wrong permissions"} {
		t.Run(tc, func(t *testing.T) {
			f := fixture(t)
			other := t.TempDir()
			sentinel := filepath.Join(other, "protected")
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			must(os.WriteFile(sentinel, []byte(sampleProgram), 0600))
			dir := f.cache("ops")
			name := filepath.Join(dir, "current")
			switch tc {
			case "public home":
				must(os.Chmod(f.home, 0777))
			case "symlink directory":
				must(os.Symlink(other, filepath.Dir(dir)))
			default:
				must(os.MkdirAll(dir, 0700))
				switch tc {
				case "public cache":
					must(os.Chmod(dir, 0755))
				case "symlink slot":
					must(os.Symlink(sentinel, name))
				case "hard link":
					must(os.Link(sentinel, name))
				case "wrong permissions":
					must(os.WriteFile(name, []byte(sampleProgram), 0600))
					must(os.Chmod(name, 0644))
				}
			}
			for range 2 {
				f.check(t, "ops", sampleProgram, len(sampleProgram))
			}
			data, err := os.ReadFile(sentinel)
			files, listErr := os.ReadDir(other)
			if err != nil || string(data) != sampleProgram || listErr != nil || len(files) != 1 {
				t.Fatal("modified an unrelated path")
			}
		})
	}
}

func TestIncompleteUpdatePreservesCache(t *testing.T) {
	f := fixture(t)
	f.check(t, "build", sampleProgram, len(sampleProgram))
	update := sampleProgram + "# updated\n"
	for _, body := range []string{update[:10], strings.Repeat("!", len(update))} {
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", Bootstrap())
		cmd.Env = []string{"HOME=" + f.home, "TMPDIR=" + f.temp}
		cmd.Stdin = strings.NewReader(fmt.Sprintf("%d %x %s deploy\n%s", len(update), sha256.Sum256([]byte(update)), f.arch, body))
		if out, err := cmd.Output(); err == nil || bytes.Contains(out, []byte("matrestra-v1")) {
			t.Fatal("started unverified program")
		}
		if files, err := os.ReadDir(f.cache("delivery")); err != nil || len(files) != 1 {
			t.Fatal("published interrupted update", err)
		}
		f.check(t, "deploy", sampleProgram, 0)
	}
}
