package engine

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

func TestExecutablePack(t *testing.T) {
	block := bytes.Repeat([]byte("test"), 1<<16)
	src := Executable{Size: 260 * int64(len(block)), Write: func(ctx context.Context, w io.Writer) error {
		for range 260 {
			if err := ctx.Err(); err != nil {
				return err
			}
			if _, err := w.Write(block); err != nil {
				return err
			}
		}
		return nil
	}}
	expected := sha256.New()
	if err := src.Write(t.Context(), expected); err != nil {
		t.Fatal(err)
	}
	sha := fmt.Sprintf("sha256:%x", expected.Sum(nil))
	rd, wr := io.Pipe()
	defer rd.Close()
	go func() { _ = wr.CloseWithError(src.pack(t.Context(), wr, sha)) }()
	tr := tar.NewReader(rd)
	h, err := tr.Next()
	if err != nil || h.Name != "Dockerfile" {
		t.Fatal(h, err)
	}
	h, err = tr.Next()
	if err != nil || h.Name != "app" || h.Size != src.Size || h.Mode != 0555 {
		t.Fatal(h, err)
	}
	digest := sha256.New()
	if n, err := io.Copy(digest, tr); err != nil || n != src.Size || !bytes.Equal(digest.Sum(nil), expected.Sum(nil)) {
		t.Fatal("truncated executable", n, err)
	}
	if _, err := tr.Next(); err != io.EOF {
		t.Fatal(err)
	}
	if _, err := rd.Read(make([]byte, 1)); err != io.EOF {
		t.Fatal(err)
	}
	if err := src.pack(t.Context(), io.Discard, domain.Sum(nil)); err != domain.ErrImage {
		t.Fatal("digest mismatch", err)
	}
	src.Size++
	if err := src.copyTo(t.Context(), io.Discard, sha); err != domain.ErrImage {
		t.Fatal("length mismatch", err)
	}
	stop := errors.New("no longer authorized")
	src.Write = func(context.Context, io.Writer) error { return stop }
	if err := src.pack(t.Context(), io.Discard, sha); !errors.Is(err, stop) {
		t.Fatal("revoked", err)
	}
}
