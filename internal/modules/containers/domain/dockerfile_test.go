package domain

import (
	"archive/tar"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

func directoryFixture(rows ...[2]string) BuildDirectory {
	return func(_ context.Context, visit func(string, int64, bool, bool, io.Reader) error) error {
		for _, v := range rows {
			if err := visit(v[0], int64(len(v[1])), false, strings.HasSuffix(v[0], "/run"), strings.NewReader(v[1])); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestBuildDirectoryIsolation(t *testing.T) {
	walk := directoryFixture([2]string{"app/.dockerignore", "*"}, [2]string{"app/Containerfile", "FROM scratch\nCOPY run /run\n"},
		[2]string{"app/Containerfile.dockerignore", "*\n!run\n!data/visible\n"},
		[2]string{"app/data/hidden", "excluded"}, [2]string{"app/data/visible", "visible"}, [2]string{"app/run", "executable"}, [2]string{"app2/run", "outside"})
	input, err := PrepareBuild(t.Context(), walk, "app", "Containerfile")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	r, err := input.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r)
	if err != nil || Sum(body) != input.Digest || int64(len(body)) != input.Bytes || input.Entries != 3 {
		t.Fatal("context not bound", err)
	}
	tr := tar.NewReader(strings.NewReader(string(body)))
	var paths []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || h.Typeflag != tar.TypeReg || h.Name == "run" && h.Mode != 0755 {
			t.Fatal(err)
		}
		paths = append(paths, h.Name)
	}
	if !slices.Equal(paths, []string{"Containerfile", "data/visible", "run"}) {
		t.Fatal(paths)
	}
	name := input.stage.file.Name()
	encrypted, err := os.ReadFile(name)
	if err != nil || strings.Contains(string(encrypted), "FROM scratch") {
		t.Fatal("unsealed context")
	}
	encrypted[0] ^= 1
	if _, err := input.stage.file.WriteAt(encrypted[:1], 0); err != nil {
		t.Fatal(err)
	}
	tampered, err := input.Open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, tampered); err == nil {
		t.Fatal("corrupt context accepted")
	}
	if input.Close() != nil {
		t.Fatal("cleanup failed")
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("context leaked")
	}
}

func TestBuildDirectoryRejectsUnsafeInput(t *testing.T) {
	for _, p := range []string{"", "/app", "../app", "sub/../../app", "./app", "app/.git/x", "C:/path", "a\\b", "a//b", "trailing ", "x\nfile", "a/.."} {
		if BuildPaths(p, "Dockerfile") || BuildPaths(".", p) {
			t.Errorf("unsafe path %q", p)
		}
	}
	file := [2]string{"Dockerfile", "FROM scratch\n"}
	for _, walk := range []BuildDirectory{
		directoryFixture([2]string{"missing", "body"}),
		directoryFixture([2]string{"Dockerfile", ""}),
		directoryFixture([2]string{".dockerignore", "!"}, file),
		directoryFixture(file, file),
		directoryFixture(file, [2]string{"dir/../../escape", "body"}),
	} {
		if v, err := PrepareBuild(t.Context(), walk, ".", "Dockerfile"); err == nil {
			v.Close()
			t.Fatal("accepted unsafe input")
		}
	}
	changed := func(ctx context.Context, visit func(string, int64, bool, bool, io.Reader) error) error {
		file[1] += "#changed\n"
		return directoryFixture(file)(ctx, visit)
	}
	if v, err := PrepareBuild(t.Context(), changed, ".", "Dockerfile"); err == nil {
		v.Close()
		t.Fatal("Dockerfile changed between reads")
	}
}
