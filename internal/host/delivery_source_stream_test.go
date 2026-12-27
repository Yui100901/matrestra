//go:build delivery || containers || complete

package host

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
)

// The disposable SSH builder must see the exact expanded objects, not a
// pointer, truncated directory listing, moved branch or a partial tar.
func TestOptInP4LargeSource(t *testing.T) {
	b := newBuildLab(t, []string{"build"}, "delivery.artifacts")
	ref := api.RepoRef{ProjectID: b.set.ProjectID, Revision: b.set.Revision}
	legacy, err := b.svc.Lock(b.actor, ref)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a pre-upgrade inline tar and exercise a real checkout.
	var pointer []byte
	if err := b.db.Read().QueryRowContext(t.Context(), "SELECT content FROM delivery_locks WHERE id=?", legacy.ID).Scan(&pointer); err != nil {
		t.Fatal(err)
	}
	k := blob.Key{Space: b.space, ID: legacy.ID}
	reader, err := k.Open(t.Context(), b.db, pointer)
	if err != nil {
		t.Fatal(err)
	}
	old, err := io.ReadAll(reader)
	reader.Close()
	if err != nil || gitstore.Digest(old) != legacy.Digest {
		t.Fatal(err)
	}
	if err := b.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE delivery_locks SET content=? WHERE id=?", old, legacy.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := k.Remove(b.db); err != nil {
		t.Fatal(err)
	}
	p := b.profile(t, api.BuildProfile{Name: "旧锁定", Products: []api.BuildProduct{{Name: "copy", Path: "copy", Kind: "file"}}, Script: "cp src/demo.txt copy"})
	if out := b.productsFromLock(t, p, legacy); out[0].Digest != gitstore.Digest([]byte("first")) {
		t.Fatal("legacy read")
	}

	lock, digest := b.largeSources(t)
	p = b.profile(t, api.BuildProfile{Name: "混合源码", Products: p.Products, Script: fmt.Sprintf(`set -eu
echo '%s  src/asset.bin' | sha256sum -c -
test "$(find src/many -type f | wc -l)" = 4100
test "$(cat src/shared/demo.txt)" = library
cmp src/shared/demo.txt dependency/demo.txt
cp src/shared/demo.txt copy`, digest)})
	if out := b.productsFromLock(t, p, lock); out[0].Digest != gitstore.Digest([]byte("library")) {
		t.Fatal("submodule snapshot")
	}
	t.Log("pinned entries", *lock.Files, "archive bytes", lock.Bytes, "lock digest", lock.Digest)
}

func (b *buildLab) largeSources(t *testing.T) (api.RepoLock, string) {
	t.Helper()
	lib := t.TempDir()
	fixtureGit(t, lib, "init", "--initial-branch=main", "-q")
	commit := commitSource(t, lib, "library")
	origin := gitstore.Origin{URL: (&url.URL{Scheme: "file", Path: lib}).String(), Repository: "demo/lib", ID: 98}
	b.svc.Origins["lib"] = origin
	path := filepath.Join(b.dir, "many", strings.Repeat("a", 180), strings.Repeat("b", 180), strings.Repeat("c", 180))
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 4100 {
		write(filepath.Join(path, fmt.Sprintf("f%05d", i)), "entry")
	}
	data := strings.Repeat("L", (17<<20)+9)
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	location := filepath.Join(b.dir, ".git", "lfs", "objects", digest[:2], digest[2:4])
	if err := os.MkdirAll(location, 0700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(location, digest), data)
	write(filepath.Join(b.dir, ".gitattributes"), "*.bin filter=lfs diff=lfs merge=lfs -text\n")
	write(filepath.Join(b.dir, "asset.bin"), fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", digest, len(data)))
	write(filepath.Join(b.dir, ".gitmodules"), "[submodule \"shared\"]\n path = shared\n url = "+origin.URL+"\n")
	fixtureGit(t, b.dir, "add", "--", "many", "asset.bin", ".gitattributes", ".gitmodules")
	fixtureGit(t, b.dir, "update-index", "--add", "--cacheinfo", "160000,"+commit+",shared")
	fixtureGit(t, b.dir, "commit", "-qm", "large checkout")
	set := b.set
	set.Items[0].LFS = true
	set.Items[0].Submodules = []api.RepoModule{{Path: "shared", Origin: "lib"}}
	set.Items = append(set.Items, api.RepoSpec{Alias: "lib", Directory: "dependency", Kind: "branch", Ref: "main", Origin: "lib"})
	b.set = b.configure(t, set)
	ref := api.RepoRef{ProjectID: b.set.ProjectID, Revision: b.set.Revision}
	lock, err := b.svc.Lock(b.actor, ref)
	if err != nil || len(lock.Pins) != 3 || lock.Bytes <= 17<<20 || lock.Files == nil || *lock.Files != 4106 {
		t.Fatal("expanded sources", err, lock)
	}
	copy, err := b.svc.Lock(b.actor, ref)
	if err != nil || lock.Digest != copy.Digest {
		t.Fatal("non-reproducible lock", err)
	}
	commitSource(t, lib, "moved")

	return lock, digest
}
