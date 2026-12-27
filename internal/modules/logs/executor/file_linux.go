package executor

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

// Older cursors store a digest of the last 64 bytes, optionally prefixed
// with skip: while discarding the tail of a long or partial record.
func checkpoint(f *os.File, offset int64) (string, error) {
	var tail [64]byte
	n := min(offset, int64(len(tail)))
	if _, err := f.ReadAt(tail[:n], offset-n); err != nil {
		return "", err
	}
	sum := sha256.Sum256(tail[:n])
	return hex.EncodeToString(sum[:]), nil
}

func fileBatch(path string, b *contract.Batch) error {
	i := strings.LastIndexByte(path, '/')
	dir, err := target.Root(path[:i])
	if err != nil {
		return err
	}
	defer dir.Close()
	f, st, err := dir.OpenLog(path[i+1:])
	if err != nil {
		return err
	}
	defer f.Close()
	epoch := fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	start := b.Next.Offset
	bookmark, discard := strings.CutPrefix(b.Next.Bookmark, "skip:")
	switch {
	case b.Next.Epoch != "" && b.Next.Epoch != epoch:
		b.Notice = "rotation"
	case start > st.Size:
		b.Notice = "truncated"
	case start > 0:
		previous, err := checkpoint(f, start)
		if err != nil {
			return err
		}
		if previous != bookmark {
			b.Notice = "truncated"
		}
	}
	if b.Notice != "" || b.Next.Epoch == "" {
		start = max(st.Size-maxChunk, 0)
		discard = start > 0
		if discard && b.Notice == "" {
			b.Notice = "gap"
		}
	}
	raw := make([]byte, min(st.Size-start, maxChunk))
	if _, err = io.ReadFull(io.NewSectionReader(f, start, int64(len(raw))), raw); err != nil {
		return err
	}
	pos := 0
	for pos < len(raw) && len(b.Lines) < maxRows {
		end := bytes.IndexByte(raw[pos:], '\n')
		if end < 0 {
			// Leave a short incomplete record for the next read. Never show
			// a suffix of a discarded long line as an independent message.
			if len(raw)-pos > maxLine || discard {
				if !discard {
					b.Lines = append(b.Lines, contract.Entry{At: time.Now().UnixMilli(), Text: masked})
				}
				pos, discard = len(raw), true
			}
			break
		}
		if !discard {
			line := bytes.TrimRight(raw[pos:pos+end], "\r")
			text := masked
			if len(line) <= maxLine && utf8.Valid(line) {
				text = string(line)
			}
			b.Lines = append(b.Lines, contract.Entry{At: time.Now().UnixMilli(), Text: text})
		}
		discard = false
		pos += end + 1
	}
	next := start + int64(pos)
	b.More = pos > 0 && next < st.Size && (len(raw) == maxChunk || len(b.Lines) == maxRows)
	digest, err := checkpoint(f, next)
	if err != nil {
		return err
	}
	if discard {
		digest = "skip:" + digest
	}
	b.Next = contract.Cursor{Epoch: epoch, Offset: next, Bookmark: digest}
	return nil
}
