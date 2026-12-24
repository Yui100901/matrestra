package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"strings"

	"github.com/Yui100901/matrestra/api"
)

const MaxProductBytes = 16 << 20
const MaxEntries = 2048

type File struct {
	Path       string `json:"path"`
	Directory  bool   `json:"directory"`
	Executable bool   `json:"executable"`
	Data       []byte `json:"data"`
}
type Content struct {
	Digest string `json:"digest"`
	Files  []File `json:"files"`
}

func Products(products []api.BuildProduct) bool {
	if len(products) > 2 {
		return false
	}
	for i, p := range products {
		if !Alias(p.Name) || !Relative(p.Path) || (p.Kind != "file" && p.Kind != "directory") {
			return false
		}
		if i == 1 && (products[0].Name == p.Name || Overlap(products[0].Path, p.Path)) {
			return false
		}
	}
	return true
}
func Platform(p string) bool {
	switch p {
	case "linux/amd64", "linux/arm64", "linux/arm", "linux/386", "linux/riscv64", "linux/ppc64le", "linux/s390x":
		return true
	}
	return false
}
func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Verify independently recomputes the sender's digest. Directories use a
// canonical order, explicit parents and exact executable bits, including empty
// directories. Links and special files have no representation in the format.
func (c Content) Verify(kind string) (int64, bool) {
	if len(c.Files) > MaxEntries {
		return 0, false
	}
	if kind == "file" {
		if len(c.Files) != 1 || c.Files[0].Directory || c.Files[0].Path != "" || c.Files[0].Data == nil || len(c.Files[0].Data) > MaxProductBytes {
			return 0, false
		}
		return int64(len(c.Files[0].Data)), digest(c.Files[0].Data) == c.Digest
	}
	if kind != "directory" || c.Files == nil {
		return 0, false
	}
	tree := sha256.New()
	tree.Write([]byte("tree-v1\x00"))
	dirs := map[string]bool{".": true}
	var prior string
	var size int64
	for _, f := range c.Files {
		if !Relative(f.Path) || !dirs[path.Dir(f.Path)] || f.Path <= prior || len(strings.Split(f.Path, "/")) > 32 {
			return 0, false
		}
		prior = f.Path
		if f.Directory {
			if f.Data != nil || f.Executable {
				return 0, false
			}
			dirs[f.Path] = true
			fmt.Fprintf(tree, "D\x00%s\x00", f.Path)
		} else {
			size += int64(len(f.Data))
			if f.Data == nil || size > MaxProductBytes {
				return 0, false
			}
			mode := "F"
			if f.Executable {
				mode = "X"
			}
			fmt.Fprintf(tree, "%s\x00%s\x00%s\x00", mode, f.Path, digest(f.Data))
		}
	}
	return size, hex.EncodeToString(tree.Sum(nil)) == c.Digest
}
func (c Content) Matches(a api.Artifact) bool {
	n, ok := c.Verify(a.Product.Kind)
	return ok && a.Bytes == n && a.Digest == c.Digest && a.Entries == len(c.Files) && a.Executable == (a.Product.Kind == "file" && c.Files[0].Executable) && Platform(a.Platform)
}
