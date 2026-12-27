package domain

import (
	"context"
	"crypto/cipher"
	"encoding/binary"
	"io"
)

const blockSize = 256 << 10

// SealBlocks uses the installation's random-nonce AEAD (or a separate
// disposable key for scratch space). Each chunk is bound to its stream and
// ordinal. The caller authenticates the exact length and digest separately.
func SealBlocks(ctx context.Context, dst io.Writer, box cipher.AEAD, scope []byte, produce func(io.Writer) error) (int64, error) {
	w := blockWriter{ctx: ctx, dst: dst, box: box, aad: make([]byte, len(scope)+8), buf: make([]byte, 0, blockSize+box.Overhead())}
	copy(w.aad, scope)
	if err := produce(&w); err != nil {
		return 0, err
	}
	if err := w.flush(); err != nil {
		return 0, err
	}
	return w.n, nil
}

type blockWriter struct {
	ctx      context.Context
	dst      io.Writer
	box      cipher.AEAD
	aad, buf []byte
	n        int64
}

func (w *blockWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		n := min(blockSize-len(w.buf), len(p))
		w.buf = append(w.buf, p[:n]...)
		p = p[n:]
		written += n
		if len(w.buf) == blockSize {
			if err := w.flush(); err != nil {
				return written, err
			}
		}
	}
	return written, nil
}
func (w *blockWriter) flush() error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if len(w.buf) == 0 {
		return nil
	}
	binary.BigEndian.PutUint64(w.aad[len(w.aad)-8:], uint64(w.n/blockSize))
	sealed := w.box.Seal(w.buf[:0], nil, w.buf, w.aad)
	n, err := w.dst.Write(sealed)
	if err != nil {
		return err
	}
	if n != len(sealed) {
		return io.ErrShortWrite
	}
	w.n += int64(len(w.buf))
	w.buf = w.buf[:0]
	return nil
}

// OpenBlocks verifies each block before exposing any of its bytes. Consumers
// must read through EOF and check the expected content digest.
func OpenBlocks(ctx context.Context, src io.Reader, box cipher.AEAD, scope []byte, size int64) io.Reader {
	r := &blockReader{ctx: ctx, src: src, box: box, aad: make([]byte, len(scope)+8), remaining: size, buf: make([]byte, blockSize+box.Overhead())}
	copy(r.aad, scope)
	return r
}

type blockReader struct {
	ctx               context.Context
	src               io.Reader
	box               cipher.AEAD
	aad, buf, pending []byte
	remaining         int64
	index             uint64
	err               error
}

func (r *blockReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if len(p) == 0 {
		return 0, nil
	}
	if len(r.pending) == 0 {
		if r.remaining < 0 {
			return 0, ErrImage
		}
		if r.remaining == 0 {
			_, r.err = io.ReadFull(r.src, r.buf[:1])
			if r.err != io.EOF {
				r.err = ErrImage
			}
			return 0, r.err
		}
		part := r.buf[:min(blockSize, r.remaining)+int64(r.box.Overhead())]
		if _, err := io.ReadFull(r.src, part); err != nil {
			r.err = ErrImage
			return 0, r.err
		}
		binary.BigEndian.PutUint64(r.aad[len(r.aad)-8:], r.index)
		r.pending, r.err = r.box.Open(part[:0], nil, part, r.aad)
		if r.err != nil {
			r.err = ErrImage
			return 0, r.err
		}
		r.remaining -= int64(len(r.pending))
		r.index++
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}
