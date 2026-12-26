package gitstore

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

func TestGitTreeCapacity(t *testing.T) {
	// Use Git objects directly so the test does not need to create thousands
	// of physical files or install git-lfs. Oversize pointers stop before fetch.
	dir, sha, source := origin(t, fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", Digest(nil), MaxContent+1))
	g := repo{root: dir, origin: source}
	objects, _, err := g.tree(t.Context(), sha)
	if err != nil || len(objects) != 1 {
		t.Fatal("pointer", err)
	}
	var limit *CapacityError
	if _, err := g.blobs(t.Context(), sha, objects, "src", true); !errors.As(err, &limit) || limit.Check.Code != "source_bytes" || !limit.Check.AtLeast || *limit.Check.Used != MaxContent+1 {
		t.Fatal("expanded LFS count", err)
	}
	var input strings.Builder
	for i := 0; i <= domain.MaxSourceFiles; i++ {
		fmt.Fprintf(&input, "100644 blob %s\tf%04d\n", objects[0].sha, i)
	}
	raw, err := g.command(t.Context(), input.String(), 128, "mktree")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.tree(t.Context(), strings.TrimSpace(string(raw))); !errors.As(err, &limit) || limit.Check.Code != "source_files" || !limit.Check.AtLeast || *limit.Check.Used != 4097 {
		t.Fatal("early file count", err)
	}
}

func TestSourceCapacity(t *testing.T) {
	reject := func(files []File, code string, used int64) {
		t.Helper()
		data, err := Archive(files)
		var limit *CapacityError
		if data != nil || !errors.Is(err, ErrSource) || !errors.As(err, &limit) {
			t.Fatal("missing diagnostic", len(data), err)
		}
		c := limit.Check
		if !c.Blocked || c.Code != code || c.AtLeast || c.Used == nil || *c.Used != used {
			t.Fatal(c)
		}
	}
	// One regular short name has a 512-byte header and a 1,024-byte
	// trailer. One more byte forces the payload into another 512-byte block.
	file := File{"src/v", 0644, make([]byte, MaxContent-1536)}
	if data, err := Archive([]File{file}); err != nil || len(data) != MaxContent {
		t.Fatal("inclusive archive boundary", len(data), err)
	}
	file.Data = append(file.Data, 'x')
	reject([]File{file}, "source_bytes", MaxContent+512)
	files := make([]File, domain.MaxSourceFiles+1)
	for i := range files {
		files[i] = File{fmt.Sprintf("unit%d/f%d", i%2, i), 0644, nil}
	}
	if _, err := Archive(files[:domain.MaxSourceFiles]); err != nil {
		t.Fatal("inclusive file count", err)
	}
	reject(files, "source_files", 4097)
}
