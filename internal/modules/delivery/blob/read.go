package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"hash"
	"io"
	"os"

	"github.com/Yui100901/matrestra/internal/platform/store"
)

// Reader checks each chunk before exposing it, and the total digest,
// physical EOF and length before releasing the final chunk.
type reader struct {
	ctx       context.Context
	file      *os.File
	remaining int64
	expected  []byte
	sum       hash.Hash
	chunk     []byte
	ready     []byte
	err       error
}

func (k Key) Open(ctx context.Context, db *store.DB, ref []byte) (io.ReadCloser, error) {
	if Inline(ref) {
		return io.NopCloser(bytes.NewReader(ref)), nil
	}
	size, _, err := Describe(ref)
	if err != nil {
		return nil, err
	}
	file, err := db.OpenStored(directory, k.name())
	if errors.Is(err, store.ErrIntegrity) {
		return nil, ErrIntegrity
	}
	if err != nil {
		return nil, err
	}
	r := &reader{ctx: ctx, file: file, remaining: size, expected: bytes.Clone(ref[RefSize-sha256.Size:]), sum: sha256.New(), chunk: make([]byte, chunkSize)}
	if size == 0 {
		if err := r.finish(); err != nil {
			file.Close()
			return nil, err
		}
	}
	return r, nil
}

func (r *reader) Close() error { return r.file.Close() }

func (r *reader) finish() error {
	var extra [1]byte
	if n, err := r.file.Read(extra[:]); n != 0 || err != io.EOF || !bytes.Equal(r.expected, r.sum.Sum(nil)) {
		return ErrIntegrity
	}
	return nil
}

func readChunk(file io.Reader, data []byte) error {
	var prefix [4 + sha256.Size]byte
	if _, err := io.ReadFull(file, prefix[:]); err != nil || int64(binary.BigEndian.Uint32(prefix[:4])) != int64(len(data)) {
		return ErrIntegrity
	}
	if _, err := io.ReadFull(file, data); err != nil {
		return ErrIntegrity
	}
	digest := sha256.Sum256(data)
	if !bytes.Equal(digest[:], prefix[4:]) {
		return ErrIntegrity
	}
	return nil
}

func (r *reader) next() error {
	if r.remaining == 0 {
		return io.EOF
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	data := r.chunk[:min(chunkSize, r.remaining)]
	if err := readChunk(r.file, data); err != nil {
		return err
	}
	r.sum.Write(data)
	r.remaining -= int64(len(data))
	if r.remaining == 0 {
		if err := r.finish(); err != nil {
			return err
		}
	}
	r.ready = data
	return nil
}

func (r *reader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.ready) == 0 {
		if r.err = r.next(); r.err != nil {
			return 0, r.err
		}
	}
	n := copy(p, r.ready)
	r.ready = r.ready[n:]
	return n, nil
}
