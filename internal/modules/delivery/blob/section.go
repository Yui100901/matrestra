package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"math"

	"github.com/Yui100901/matrestra/internal/platform/store"
)

// ReadSection is for a previously verified source member. The caller must
// authenticate the offset, size and member digest against the parent lock.
// Recheck every touched chunk without rescanning the entire tar in a writer.
func (k Key) ReadSection(ctx context.Context, db *store.DB, ref []byte, offset, n int64) ([]byte, error) {
	if k.Artifact || offset < 0 || n <= 0 || n > chunkSize {
		return nil, ErrIntegrity
	}
	if Inline(ref) {
		if offset > int64(len(ref))-n {
			return nil, ErrIntegrity
		}
		return bytes.Clone(ref[offset : offset+n]), nil
	}
	size, _, err := Describe(ref)
	if err != nil || offset > size-n {
		return nil, ErrIntegrity
	}
	f, err := db.OpenStored(directory, k.name())
	if err != nil {
		return nil, ErrIntegrity
	}
	defer f.Close()
	const record = chunkSize + 4 + sha256.Size
	index := offset / chunkSize
	if index > math.MaxInt64/record {
		return nil, ErrIntegrity
	}
	if _, err = f.Seek(index*record, io.SeekStart); err != nil {
		return nil, ErrIntegrity
	}
	buf := make([]byte, min(int64(chunkSize), size))
	defer clear(buf)
	result := make([]byte, n)
	dst := result
	for len(dst) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data := buf[:min(int64(chunkSize), size-index*chunkSize)]
		if err := readChunk(f, data); err != nil {
			return nil, err
		}
		copied := copy(dst, data[offset%chunkSize:])
		dst = dst[copied:]
		offset += int64(copied)
		index++
	}
	return result, nil
}
