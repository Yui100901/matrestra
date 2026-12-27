package domain

import (
	"bytes"
	"encoding/binary"
	"io"
	"reflect"
	"testing"
)

func TestDeliveryFrameBoundaries(t *testing.T) {
	c := Content{Digest: "digest", Files: []File{
		{Path: "assets", Directory: true},
		{Path: "assets/图", Data: []byte{0, 'E', 0xff}},
		{Path: "bin", Data: []byte{}, Executable: true},
		{Path: "empty", Directory: true},
	}}
	var w bytes.Buffer
	if err := c.Encode(&w); err != nil {
		t.Fatal(err)
	}
	if out, err := Decode(bytes.NewReader(w.Bytes()), c.Digest); err != nil || !reflect.DeepEqual(c, out) {
		t.Fatal(out, err)
	}
	for i := 0; i < w.Len(); i++ {
		if _, err := Decode(bytes.NewReader(w.Bytes()[:i]), c.Digest); err == nil {
			t.Fatal("truncated", i)
		}
	}
	var huge [17]byte
	huge[0] = 'F'
	binary.BigEndian.PutUint64(huge[1:9], 1<<47)
	for _, b := range [][]byte{huge[:], []byte("L"), []byte("EE")} {
		if _, err := Decode(bytes.NewReader(b), ""); err == nil {
			t.Fatal("bad frame")
		}
	}
	if err := Walk(&w, func(Entry, io.Reader) error { return nil }); err == nil {
		t.Fatal("visitor did not consume all data")
	}
	var escape bytes.Buffer
	if err := (Entry{Path: "../outside"}).Header(&escape); err != nil {
		t.Fatal(err)
	}
	if err := End(&escape); err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(&escape, ""); err == nil {
		t.Fatal("out-of-root path")
	}
}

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
