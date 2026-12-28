package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
)

// A correct tree digest is insufficient if an old executor transmitted
// forbidden workspace entries. The same rule applies to old inline rows.
func TestWorkspaceIntakeAndHistory(t *testing.T) {
	for _, name := range []string{".env.local", ".matrestra", "private.key", "private.key.example"} {
		content := domain.Content{Files: []domain.File{
			{Path: "src", Directory: true},
			{Path: "src/" + name, Data: []byte("fixture")},
		}}
		var b bytes.Buffer
		if err := content.Encode(&b); err != nil {
			t.Fatal(err)
		}
		m, err := domain.Inspect(bytes.NewReader(b.Bytes()), "directory", nil)
		if err != nil {
			t.Fatal(err)
		}
		content.Digest = m.Digest
		trailer, err := hex.DecodeString(m.Digest)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(trailer)
		for _, root := range []string{".", "assets"} {
			a := api.Artifact{Product: api.BuildProduct{Name: "files", Kind: "directory", Path: root},
				Platform: "linux/amd64", Digest: m.Digest, Entries: m.Entries, Bytes: m.Bytes}
			if root == "." {
				a.ExcludePaths = []string{"src/private.key"}
			}
			if !content.Matches(a) {
				t.Fatal("invalid fixture")
			}
			old := original{Meta: a, Content: content}
			got, recvErr := readProduct(bytes.NewReader(b.Bytes()), a.Product, a.ExcludePaths, io.Discard)
			reuseErr := old.check(context.Background(), nil, "", nil)
			if root == "." && name != "private.key.example" {
				if !errors.Is(recvErr, domain.ErrWorkspaceExcluded) || !errors.Is(reuseErr, domain.ErrWorkspaceExcluded) {
					t.Fatalf("excluded entry %q reached intake or history: %v %v", name, recvErr, reuseErr)
				}
			} else if recvErr != nil || reuseErr != nil || got != m {
				t.Fatalf("identity changed for %s %q: %v %v", root, name, recvErr, reuseErr)
			}
		}
	}
}
