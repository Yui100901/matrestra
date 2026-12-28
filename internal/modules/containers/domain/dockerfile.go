package domain

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/moby/patternmatcher"
	"github.com/moby/patternmatcher/ignorefile"
)

var (
	ErrBuildPath    = errors.New("invalid Dockerfile or context")
	ErrIgnore       = errors.New("invalid Docker ignore rules")
	ErrBuildStorage = errors.New("cannot stage build directory")
)

// The delivery adapter measures the entire tree during each walk. A visitor
// can skip a body without excluding it from verification of the original.
type BuildDirectory = func(context.Context, func(string, int64, bool, bool, io.Reader) error) error

func buildPath(name string) bool {
	if !utf8.ValidString(name) || name == "" || path.IsAbs(name) || path.Clean(name) != name ||
		strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasSuffix(part, ".") || strings.TrimSpace(part) != part || strings.EqualFold(part, ".git") || strings.EqualFold(part, ".lfsconfig") {
			return false
		}
	}
	return true
}

func BuildPaths(root, file string) bool {
	return (root == "." || buildPath(root)) && buildPath(file) && file != ".dockerignore"
}

// BuildContext owns a single deterministic, encrypted tar stream. The
// ephemeral key never enters the operation record. Neither the manager's
// working directory nor any remote workspace is used to resolve paths.
type BuildContext struct {
	Arguments                      map[string]string `json:"-"`
	Dockerfile, FileDigest, Digest string
	Bytes                          int64
	Entries                        int
	stage                          *stagedLayers
	wire                           int64
}

func (b *BuildContext) Close() error { return b.stage.close() }

func (b *BuildContext) Open(ctx context.Context) (io.Reader, error) {
	if b == nil || b.stage == nil || b.stage.file == nil || !Digest(b.Digest) || !Digest(b.FileDigest) || b.Bytes <= 0 || b.Entries < 1 {
		return nil, ErrImage
	}
	return OpenBlocks(ctx, io.NewSectionReader(b.stage.file, 0, b.wire), b.stage.box, []byte(b.FileDigest), b.Bytes), nil
}

func PrepareBuild(ctx context.Context, walk BuildDirectory, root, file string) (*BuildContext, error) {
	if !BuildPaths(root, file) || walk == nil {
		return nil, ErrBuildPath
	}
	prefix := ""
	if root != "." {
		prefix = root + "/"
	}
	b := &BuildContext{Dockerfile: file}
	var patterns, override []string
	var specific bool
	err := walk(ctx, func(name string, size int64, dir, _ bool, body io.Reader) error {
		if !buildPath(name) {
			return ErrBuildPath
		}
		name, ok := strings.CutPrefix(name, prefix)
		if !ok || dir {
			return nil
		}
		switch name {
		case file:
			h := sha256.New()
			if n, err := io.Copy(h, body); err != nil || n != size || n == 0 {
				return ErrBuildPath
			}
			b.FileDigest = "sha256:" + hex.EncodeToString(h.Sum(nil))
		case ".dockerignore", file + ".dockerignore":
			rules, err := ignorefile.ReadAll(body)
			if err != nil {
				return ErrIgnore
			}
			if name == ".dockerignore" {
				patterns = rules
			} else {
				override, specific = rules, true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if b.FileDigest == "" {
		return nil, ErrBuildPath
	}
	if specific {
		patterns = override
	}
	matcher, err := patternmatcher.New(patterns)
	if err != nil {
		return nil, ErrIgnore
	}
	b.stage, err = newLayers()
	if err != nil {
		return nil, ErrBuildStorage
	}
	digest := sha256.New()
	b.Bytes, err = SealBlocks(ctx, b.stage.file, b.stage.box, []byte(b.FileDigest), func(dst io.Writer) error {
		return b.pack(ctx, walk, prefix, matcher, io.MultiWriter(dst, digest))
	})
	if err != nil {
		_ = b.Close()
		return nil, err
	}
	if b.wire, err = b.stage.file.Seek(0, io.SeekCurrent); err != nil || b.stage.file.Sync() != nil {
		_ = b.Close()
		return nil, ErrBuildStorage
	}
	b.Digest = "sha256:" + hex.EncodeToString(digest.Sum(nil))
	return b, nil
}

func (b *BuildContext) pack(ctx context.Context, walk BuildDirectory, prefix string, matcher *patternmatcher.PatternMatcher, dst io.Writer) error {
	tw := tar.NewWriter(dst)
	found := false
	buf := make([]byte, 128<<10)
	var prior string
	err := walk(ctx, func(full string, size int64, dir, executable bool, body io.Reader) error {
		if !buildPath(full) || full <= prior {
			return ErrBuildPath
		}
		prior = full
		name, ok := strings.CutPrefix(full, prefix)
		if !ok {
			return nil
		}
		ignored, err := matcher.MatchesOrParentMatches(name)
		if err != nil {
			return ErrIgnore
		}
		if ignored && name != b.Dockerfile {
			return nil
		}
		header := &tar.Header{Name: name, Size: size, Mode: 0644, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
		if dir {
			header.Typeflag, header.Mode = tar.TypeDir, 0755
		} else if executable {
			header.Mode = 0755
		}
		if err := tw.WriteHeader(header); err != nil {
			return ErrBuildStorage
		}
		b.Entries++
		if dir {
			return nil
		}
		var w io.Writer = tw
		var digest hash.Hash
		if name == b.Dockerfile {
			digest = sha256.New()
			w = io.MultiWriter(tw, digest)
		}
		n, err := io.CopyBuffer(w, body, buf)
		if err != nil || n != size {
			return ErrBuildStorage
		}
		if name == b.Dockerfile {
			found = "sha256:"+hex.EncodeToString(digest.Sum(nil)) == b.FileDigest
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !found {
		return ErrBuildPath
	}
	if tw.Close() != nil {
		return ErrBuildStorage
	}
	return nil
}
