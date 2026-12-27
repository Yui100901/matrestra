package domain

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strings"
)

var ErrFrame = errors.New("invalid delivery entry stream")

// An entry starts with D, F or X, then two unsigned big-endian 64-bit
// lengths (UTF-8 relative path and payload), then the exact bytes. E ends
// this product. Empty directories and zero-byte files are distinct.
type Entry struct {
	Path                  string
	Directory, Executable bool
	Size                  int64
}

func (e Entry) Header(w io.Writer) error {
	if e.Size < 0 || e.Directory && (e.Size != 0 || e.Executable) {
		return ErrFrame
	}
	var b [17]byte
	b[0] = 'F'
	if e.Directory {
		b[0] = 'D'
	} else if e.Executable {
		b[0] = 'X'
	}
	binary.BigEndian.PutUint64(b[1:9], uint64(len(e.Path)))
	binary.BigEndian.PutUint64(b[9:], uint64(e.Size))
	if _, err := w.Write(b[:]); err != nil {
		return err
	}
	_, err := io.WriteString(w, e.Path)
	return err
}

func End(w io.Writer) error {
	_, err := w.Write([]byte{'E'})
	return err
}

func (c Content) Encode(w io.Writer) error {
	for _, f := range c.Files {
		e := Entry{Path: f.Path, Directory: f.Directory, Executable: f.Executable, Size: int64(len(f.Data))}
		if err := e.Header(w); err != nil {
			return err
		}
		if _, err := w.Write(f.Data); err != nil {
			return err
		}
	}
	return End(w)
}

// Walk stops at the product boundary so the same format can carry multiple
// outputs. Never allocate based on an unchecked wire length.
func Walk(r io.Reader, visit func(Entry, io.Reader) error) error {
	var header [17]byte
	var chunk [4096]byte
	for {
		if _, err := io.ReadFull(r, header[:1]); err != nil {
			return errors.Join(ErrFrame, err)
		}
		mode := header[0]
		if mode == 'E' {
			return nil
		}
		if mode != 'D' && mode != 'F' && mode != 'X' {
			return ErrFrame
		}
		if _, err := io.ReadFull(r, header[1:]); err != nil {
			return errors.Join(ErrFrame, err)
		}
		length, size := binary.BigEndian.Uint64(header[1:9]), binary.BigEndian.Uint64(header[9:])
		if length > math.MaxInt || size > math.MaxInt64 || mode == 'D' && size != 0 {
			return ErrFrame
		}
		var path strings.Builder
		for length > 0 {
			n := min(length, uint64(len(chunk)))
			if _, err := io.ReadFull(r, chunk[:n]); err != nil {
				return errors.Join(ErrFrame, err)
			}
			path.Write(chunk[:n])
			length -= n
		}
		e := Entry{Path: path.String(), Executable: mode == 'X', Directory: mode == 'D', Size: int64(size)}
		if e.Path != "" && !Relative(e.Path) {
			return ErrFrame
		}
		data := io.LimitedReader{R: r, N: e.Size}
		if err := visit(e, &data); err != nil {
			return err
		}
		if data.N != 0 {
			return ErrFrame
		}
	}
}

func EndOfStream(r io.Reader) error {
	var rest [1]byte
	if _, err := io.ReadFull(r, rest[:]); err != io.EOF {
		return ErrFrame
	}
	return nil
}

// Decode is the adapter for the current in-memory deployment executor.
// Persistent streams and transport share the same encoding.
func Decode(r io.Reader, digest string) (Content, error) {
	out := Content{Digest: digest, Files: []File{}}
	err := Walk(r, func(e Entry, body io.Reader) error {
		f := File{Path: e.Path, Executable: e.Executable, Directory: e.Directory}
		if !e.Directory {
			b := bytes.NewBuffer([]byte{})
			if _, err := b.ReadFrom(body); err != nil {
				return err
			}
			f.Data = b.Bytes()
		}
		out.Files = append(out.Files, f)
		return nil
	})
	if err != nil {
		return Content{}, err
	}
	if err := EndOfStream(r); err != nil {
		return Content{}, err
	}
	return out, nil
}
