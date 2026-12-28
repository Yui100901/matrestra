package domain

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
)

// Reopen layers for independent verification, Docker and registry transfers.
// The file contains only ciphertext under a disposable key. Nothing from
// the archive is used as a local filename.
type stagedLayers struct {
	file   *os.File
	box    cipher.AEAD
	layers []segment
}
type segment struct {
	offset, wire int64
	descriptor   Descriptor
}

func newLayers() (*stagedLayers, error) {
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key[:])
	clear(key[:])
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	f, err := os.CreateTemp("", "matrestra-image-*")
	if err != nil {
		return nil, err
	}
	return &stagedLayers{file: f, box: box}, nil
}

func (i Image) Close() error {
	return i.staged.close()
}

func (s *stagedLayers) close() error {
	if s == nil || s.file == nil {
		return nil
	}
	name := s.file.Name()
	err := s.file.Close()
	s.file = nil
	s.box = nil
	if e := os.Remove(name); e != nil {
		return e
	}
	return err
}

func (s *stagedLayers) collect(ctx context.Context, r io.Reader, size int64) (segment, error) {
	if size < 1 {
		return segment{}, ErrImage
	}
	start, err := s.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return segment{}, err
	}
	input := bufio.NewReader(r)
	magic, _ := input.Peek(2)
	kind := Raw
	if bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		kind = Gzip
	}
	h := sha256.New()
	n, err := SealBlocks(ctx, s.file, s.box, binary.BigEndian.AppendUint64(nil, uint64(start)), func(dst io.Writer) error {
		n, err := io.CopyN(io.MultiWriter(dst, h), input, size)
		if err != nil || n != size {
			if err != nil {
				return err
			}
			return ErrImage
		}
		if _, err = input.ReadByte(); err != io.EOF {
			return ErrImage
		}
		return nil
	})
	if err != nil {
		return segment{}, err
	}
	end, err := s.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return segment{}, err
	}
	return segment{start, end - start, Descriptor{MediaType: kind, Size: n, Digest: "sha256:" + hex.EncodeToString(h.Sum(nil))}}, nil
}

func (s *stagedLayers) open(ctx context.Context, v segment) io.Reader {
	return OpenBlocks(ctx, io.NewSectionReader(s.file, v.offset, v.wire), s.box, binary.BigEndian.AppendUint64(nil, uint64(v.offset)), v.descriptor.Size)
}
func (s *stagedLayers) metadata(ctx context.Context, v segment) ([]byte, error) {
	if v.descriptor.Size < 1 || v.descriptor.Size > MaxMeta {
		return nil, ErrImage
	}
	data, err := io.ReadAll(s.open(ctx, v))
	if err != nil || !v.descriptor.Matches(data) {
		return nil, ErrImage
	}
	return data, nil
}

// StageArchive accepts a single docker-save row. Ignore tags and rebuild
// only the verified objects. The same manifest pin works on containerd and
// on classic Docker stores that expose the config ID instead.
func StageArchive(ctx context.Context, src io.Reader, id, platform string) (Image, error) {
	if !Digest(id) {
		return Image{}, ErrImage
	}
	return stageArchive(ctx, src, id, platform)
}

// StageUpload derives a new local identity from an untrusted docker-save
// archive. It never takes a repository name or a tag from that archive.
func StageUpload(ctx context.Context, src io.Reader, platform string) (Image, error) {
	return stageArchive(ctx, src, "", platform)
}

func stageArchive(ctx context.Context, src io.Reader, id, platform string) (Image, error) {
	if !Platform(platform) {
		return Image{}, ErrImage
	}
	s, err := newLayers()
	if err != nil {
		return Image{}, err
	}
	img := Image{staged: s}
	keep := false
	defer func() {
		if !keep {
			img.Close()
		}
	}()
	files, records, err := s.readDockerSave(ctx, src, 1)
	if err != nil {
		return Image{}, err
	}
	if err := img.loadRow(ctx, files, records[0], id); err != nil || img.VerifyContext(ctx, img.Pin(platform)) != nil {
		return Image{}, ErrImage
	}
	keep = true
	return img, nil
}

func (s *stagedLayers) readDockerSave(ctx context.Context, src io.Reader, limit int) (map[string]segment, []row, error) {
	files := map[string]segment{}
	tr := tar.NewReader(src)
	for count := 0; ; count++ {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || count > 1024 || len(header.Name) > 256 || strings.ContainsAny(header.Name, ":\r\n") {
			return nil, nil, ErrImage
		}
		if header.Typeflag == tar.TypeDir {
			if !validPath(strings.TrimSuffix(header.Name, "/")) {
				return nil, nil, ErrImage
			}
			continue
		}
		if header.Typeflag != tar.TypeReg || !validPath(header.Name) || header.Size < 1 {
			return nil, nil, ErrImage
		}
		if _, duplicate := files[header.Name]; duplicate {
			return nil, nil, ErrImage
		}
		part, err := s.collect(ctx, tr, header.Size)
		if err != nil {
			return nil, nil, err
		}
		if strings.HasPrefix(header.Name, "blobs/sha256/") && header.Name != blobName(part.descriptor.Digest) {
			return nil, nil, ErrImage
		}
		files[header.Name] = part
	}
	// Verify the last authenticated block and any trailing tar padding.
	if _, err := io.Copy(padding{}, src); err != nil {
		return nil, nil, err
	}
	data, err := s.metadata(ctx, files["manifest.json"])
	var rows []row
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) < 1 || len(rows) > limit {
		return nil, nil, ErrImage
	}
	return files, rows, nil
}

func (img *Image) loadRow(ctx context.Context, files map[string]segment, entry row, id string) error {
	if len(entry.Layers) > 128 {
		return ErrImage
	}
	s := img.staged
	var err error
	img.Config, err = s.metadata(ctx, files[entry.Config])
	if err != nil {
		return err
	}
	m := Manifest{SchemaVersion: 2, MediaType: OCI, Config: Describe(Config, img.Config)}
	for _, name := range entry.Layers {
		part, ok := files[name]
		if !ok {
			return ErrImage
		}
		s.layers = append(s.layers, part)
		m.Layers = append(m.Layers, part.descriptor)
	}
	if id == "" || id == m.Config.Digest {
		img.Manifest, err = json.Marshal(m)
	} else {
		img.Manifest, err = s.metadata(ctx, files[blobName(id)])
		if err != nil || Sum(img.Manifest) != id {
			return ErrImage
		}
	}
	return err
}

type padding struct{}

func (padding) Write(b []byte) (int, error) {
	for i, v := range b {
		if v != 0 {
			return i, ErrImage
		}
	}
	return len(b), nil
}

// StageRegistry validates each exact-length response and never retains a
// remote response body after advancing to the next descriptor.
func StageRegistry(ctx context.Context, data []byte, pin, platform string, fetch func(Descriptor) (io.ReadCloser, error)) (Image, error) {
	m, err := ParseManifest(data, pin)
	if err != nil || !Platform(platform) {
		return Image{}, ErrImage
	}
	s, err := newLayers()
	if err != nil {
		return Image{}, err
	}
	img := Image{Manifest: data, staged: s}
	keep := false
	defer func() {
		if !keep {
			img.Close()
		}
	}()
	for k, d := range append([]Descriptor{m.Config}, m.Layers...) {
		rc, err := fetch(d)
		if err != nil {
			return Image{}, err
		}
		v, err := s.collect(ctx, rc, d.Size)
		rc.Close()
		if err != nil {
			return Image{}, err
		}
		if v.descriptor.Digest != d.Digest {
			return Image{}, ErrImage
		}
		if k == 0 {
			img.Config, err = s.metadata(ctx, v)
			if err != nil {
				return Image{}, err
			}
		} else {
			s.layers = append(s.layers, v)
		}
	}
	if img.VerifyContext(ctx, Pin{m.Config.Digest, pin, platform}) != nil {
		return Image{}, ErrImage
	}
	keep = true
	return img, nil
}
