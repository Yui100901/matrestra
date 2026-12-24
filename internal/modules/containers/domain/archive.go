package domain

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"io"
	"path"
	"strings"
)

// docker save emits one row per image. Never pass the original tag bindings,
// repositories map, arbitrary paths or unknown members to another daemon.
type row struct {
	Config   string
	RepoTags []string
	Layers   []string
}

const ArchiveLimit = MaxImage + 4*MaxMeta

func ReadArchive(b []byte, id, platform string) (Image, error) {
	if len(b) > ArchiveLimit || !Digest(id) {
		return Image{}, ErrImage
	}
	files := map[string][]byte{}
	tr := tar.NewReader(bytes.NewReader(b))
	for count := 0; ; count++ {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || count > 1024 || len(h.Name) > 256 {
			return Image{}, ErrImage
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		if h.Typeflag != tar.TypeReg || !validPath(h.Name) || files[h.Name] != nil ||
			h.Size < 1 || h.Size > MaxImage {
			return Image{}, ErrImage
		}
		data, err := io.ReadAll(io.LimitReader(tr, h.Size+1))
		if err != nil || int64(len(data)) != h.Size {
			return Image{}, ErrImage
		}
		files[h.Name] = data
	}
	var rows []row
	if len(files["manifest.json"]) > MaxMeta || json.Unmarshal(files["manifest.json"], &rows) != nil || len(rows) != 1 || len(rows[0].Layers) > 128 {
		return Image{}, ErrImage
	}
	i := Image{Config: files[rows[0].Config]}
	m := Manifest{SchemaVersion: 2, MediaType: OCI, Config: Describe(Config, i.Config)}
	for _, name := range rows[0].Layers {
		data := files[name]
		kind := Raw
		if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
			kind = Gzip
		}
		i.Layers = append(i.Layers, data)
		m.Layers = append(m.Layers, Describe(kind, data))
	}
	i.Manifest, _ = json.Marshal(m)
	if id != m.Config.Digest {
		// containerd identifies an image by the selected manifest descriptor.
		// Verify the original manifest, never infer this ID from a tag.
		i.Manifest = files[blobName(id)]
		if Sum(i.Manifest) != id {
			return Image{}, ErrImage
		}
	}
	if i.Verify(i.Pin(platform)) != nil {
		return Image{}, ErrImage
	}
	return i, nil
}

func validPath(s string) bool {
	return s != "" && path.Clean(s) == s && !path.IsAbs(s) && s != "." && s != ".." && !strings.HasPrefix(s, "../") && !strings.ContainsAny(s, "\\\x00")
}

func WriteFile(tw *tar.Writer, name string, b []byte, mode int64) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Typeflag: tar.TypeReg, Size: int64(len(b))}); err != nil {
		return err
	}
	_, err := tw.Write(b)
	return err
}

func blobName(d string) string { return "blobs/sha256/" + d[7:] }

// A tagless OCI layout and the compatible docker-save row share the same
// blobs. This preserves the exact manifest across Engine storage backends.
func (i Image) Archive(p Pin) ([]byte, error) {
	if err := i.Verify(p); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	entry := row{Config: blobName(p.ID), RepoTags: []string{}}
	m, err := ParseManifest(i.Manifest, p.Manifest)
	if err != nil {
		return nil, err
	}
	index, _ := json.Marshal(struct {
		Version   int          `json:"schemaVersion"`
		Manifests []Descriptor `json:"manifests"`
	}{2, []Descriptor{Describe(m.MediaType, i.Manifest)}})
	if WriteFile(tw, "oci-layout", []byte(`{"imageLayoutVersion":"1.0.0"}`), 0600) != nil ||
		WriteFile(tw, "index.json", index, 0600) != nil ||
		WriteFile(tw, blobName(p.Manifest), i.Manifest, 0600) != nil {
		return nil, ErrImage
	}
	if err := WriteFile(tw, entry.Config, i.Config, 0600); err != nil {
		return nil, err
	}
	written := map[string]bool{}
	for _, b := range i.Layers {
		name := blobName(Sum(b))
		if !written[name] {
			if err := WriteFile(tw, name, b, 0600); err != nil {
				return nil, err
			}
			written[name] = true
		}
		entry.Layers = append(entry.Layers, name)
	}
	data, _ := json.Marshal([]row{entry})
	if WriteFile(tw, "manifest.json", data, 0600) != nil || tw.Close() != nil {
		return nil, ErrImage
	}
	return buf.Bytes(), nil
}
