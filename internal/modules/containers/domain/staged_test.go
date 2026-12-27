package domain

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"testing"
)

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func largeImage(t testing.TB, size int64, compressed bool) Image {
	t.Helper()
	h := sha256.New()
	if _, err := io.CopyN(h, zeros{}, size); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("sha256:%x", h.Sum(nil))
	cfg := []byte(fmt.Sprintf(`{"architecture":"amd64","os":"linux","rootfs":{"type":"layers","diff_ids":[%q]}}`, digest))
	layer := Descriptor{MediaType: Raw, Size: size, Digest: digest}
	var body io.Reader = io.LimitReader(zeros{}, size)
	if compressed {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		if _, err := io.CopyN(z, zeros{}, size); err != nil || z.Close() != nil {
			t.Fatal(err)
		}
		layer = Describe(Gzip, buf.Bytes())
		body = &buf
	}
	m := Manifest{SchemaVersion: 2, MediaType: OCI, Config: Describe(Config, cfg), Layers: []Descriptor{layer}}
	data, _ := json.Marshal(m)
	img, err := StageRegistry(t.Context(), data, Sum(data), "linux/amd64", func(d Descriptor) (io.ReadCloser, error) {
		if d.MediaType == Config {
			return io.NopCloser(bytes.NewReader(cfg)), nil
		}
		return io.NopCloser(body), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return img
}
func roundTrip(t testing.TB, img Image) {
	t.Helper()
	p := img.Pin("linux/amd64")
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() { err := img.WriteArchive(t.Context(), w, p); w.CloseWithError(err); done <- err }()
	clone, err := StageArchive(t.Context(), r, p.Manifest, p.Platform)
	r.Close()
	defer clone.Close()
	if produce := <-done; err != nil || produce != nil || clone.Pin(p.Platform) != p || clone.Verify(p) != nil {
		t.Fatal("streamed image", err, produce)
	}
}
func TestStageLargeLayers(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		img := largeImage(t, 65<<20+1, compressed)
		name := img.staged.file.Name()
		roundTrip(t, img)
		if len(img.Layers) != 0 {
			t.Fatal("in-memory layer")
		}
		if err := img.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatal("left scratch", err)
		}
	}
}
func TestStageCompatibilityAndRejectedInput(t *testing.T) {
	ctx := t.Context()
	for _, compressed := range []bool{false, true} {
		src := sample(compressed)
		p := src.Pin("linux/amd64")
		raw, err := src.Archive(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{p.ID, p.Manifest} {
			img, err := StageArchive(ctx, bytes.NewReader(raw), id, p.Platform)
			if err != nil {
				t.Fatal(err)
			}
			defer img.Close()
			var out bytes.Buffer
			if err = img.WriteArchive(ctx, &out, p); err != nil || !bytes.Equal(raw, out.Bytes()) {
				t.Fatal("changed canonical archive", err)
			}
			at := img.staged.layers[0].offset
			var one [1]byte
			if _, err := img.staged.file.ReadAt(one[:], at); err != nil {
				t.Fatal(err)
			}
			one[0] ^= 1
			if _, err := img.staged.file.WriteAt(one[:], at); err != nil {
				t.Fatal(err)
			}
			if img.Verify(p) == nil {
				t.Fatal("scratch damage ignored")
			}
		}
		for _, bad := range [][]byte{raw[:len(raw)/2], append(bytes.Clone(raw), 1), bytes.Replace(raw, src.Layers[0], make([]byte, len(src.Layers[0])), 1)} {
			got, err := StageArchive(ctx, bytes.NewReader(bad), p.Manifest, p.Platform)
			got.Close()
			if err == nil {
				t.Fatal("accepted corrupt archive")
			}
		}
		c, cancel := context.WithCancel(ctx)
		cancel()
		if got, err := StageArchive(c, bytes.NewReader(raw), p.ID, p.Platform); err == nil {
			got.Close()
			t.Fatal("cancelled")
		}
		if got, err := StageArchive(ctx, bytes.NewReader(raw), p.ID, "linux/arm64"); err == nil {
			got.Close()
			t.Fatal("wrong platform")
		}
	}
}
func TestAuthenticatedChunks(t *testing.T) {
	ctx := t.Context()
	block, _ := aes.NewCipher(make([]byte, 32))
	box, _ := cipher.NewGCMWithRandomNonce(block)
	input := bytes.Repeat([]byte("hello"), 2*blockSize/5+3)
	var buf bytes.Buffer
	scope := []byte("test-1")
	n, err := SealBlocks(ctx, &buf, box, scope, func(w io.Writer) error { _, err := w.Write(input); return err })
	if err != nil || n != int64(len(input)) {
		t.Fatal(n, err)
	}
	read := func(body, key []byte) ([]byte, error) {
		return io.ReadAll(OpenBlocks(ctx, bytes.NewReader(body), box, key, n))
	}
	data := buf.Bytes()
	if v, err := read(data, scope); err != nil || !bytes.Equal(v, input) {
		t.Fatal("round trip", len(v), err)
	}
	swapped := bytes.Clone(data)
	unit := blockSize + box.Overhead()
	copy(swapped[:unit], data[unit:unit*2])
	copy(swapped[unit:], data[:unit])
	for _, bad := range [][]byte{data[:len(data)-1], data[:unit], append(bytes.Clone(data), 1), swapped} {
		if _, err := read(bad, scope); err == nil {
			t.Fatal("bad block sequence")
		}
	}
	if v, err := read(data, []byte("test-2")); err == nil || len(v) != 0 {
		t.Fatal("other owner")
	}
}
func BenchmarkStagedTransfer(b *testing.B) {
	for _, n := range []int64{1, 65} {
		b.Run(fmt.Sprintf("%dMiB", n), func(b *testing.B) {
			img := largeImage(b, n<<20, false)
			defer img.Close()
			b.ReportAllocs()
			b.SetBytes(n << 20)
			b.ResetTimer()
			for k := 0; k < b.N; k++ {
				roundTrip(b, img)
			}
		})
	}
}
