package domain

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestBuildDirectoryMeasuresSkippedBodies(t *testing.T) {
	body := Content{Files: []File{
		{Path: "Dockerfile", Data: []byte("FROM scratch\n")},
		{Path: "data", Directory: true},
		{Path: "data/run", Executable: true, Data: []byte("hello")},
		{Path: "ignored", Data: []byte("still authenticated")},
	}}
	var stream bytes.Buffer
	encode := func() []byte {
		stream.Reset()
		if err := body.Encode(&stream); err != nil {
			t.Fatal(err)
		}
		return stream.Bytes()
	}
	want, err := Inspect(bytes.NewReader(encode()), "directory", nil)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	visit := func(e Entry, src io.Reader) error {
		seen++
		if e.Path == "data/run" {
			_, err := io.CopyN(io.Discard, src, 1)
			return err
		}
		return nil
	}
	v, err := InspectDirectory(bytes.NewReader(encode()), visit)
	if err != nil || v != want || seen != len(body.Files) {
		t.Fatal(v, err, seen)
	}
	body.Files[3].Data[0] ^= 1
	other, err := InspectDirectory(bytes.NewReader(encode()), visit)
	if err != nil || other.Digest == v.Digest {
		t.Fatal("skipped body is not authenticated")
	}
	data := encode()
	if _, err := InspectDirectory(bytes.NewReader(data[:len(data)-2]), visit); err == nil {
		t.Fatal("accepted truncated skipped body")
	}
	reject := errors.New("cancel")
	if _, err := InspectDirectory(bytes.NewReader(encode()), func(Entry, io.Reader) error { return reject }); !errors.Is(err, reject) {
		t.Fatal("lost visitor cancellation")
	}
}
