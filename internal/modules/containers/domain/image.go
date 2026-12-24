// Package domain defines the portable data formats. An Engine image ID is
// the digest of the config. Registry references identify a manifest instead.
package domain

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
)

const (
	MaxImage     = 64 << 20
	MaxMeta      = 1 << 20
	OCI          = "application/vnd.oci.image.manifest.v1+json"
	Schema2      = "application/vnd.docker.distribution.manifest.v2+json"
	Config       = "application/vnd.oci.image.config.v1+json"
	Raw          = "application/vnd.oci.image.layer.v1.tar"
	Gzip         = Raw + "+gzip"
	DockerConfig = "application/vnd.docker.container.image.v1+json"
	DockerLayer  = "application/vnd.docker.image.rootfs.diff.tar.gzip"
)

var ErrImage = errors.New("unverified image or platform")
var digest = regexp.MustCompile("^sha256:[0-9a-f]{64}$")

func Digest(s string) bool { return digest.MatchString(s) }
func Sum(data []byte) string {
	d := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(d[:])
}

// Variants with additional ISA requirements are deliberately unsupported.
func Platform(p string) bool { return p == "linux/amd64" || p == "linux/arm64" }

type Descriptor struct {
	MediaType string   `json:"mediaType"`
	Digest    string   `json:"digest"`
	Size      int64    `json:"size"`
	URLs      []string `json:"urls,omitempty"`
}

func Describe(kind string, data []byte) Descriptor {
	return Descriptor{MediaType: kind, Digest: Sum(data), Size: int64(len(data))}
}

func (d Descriptor) valid(kinds ...string) bool {
	return slices.Contains(kinds, d.MediaType) && len(d.URLs) == 0 && Digest(d.Digest) && d.Size > 0 && d.Size <= MaxImage
}

func (d Descriptor) Matches(b []byte) bool { return int64(len(b)) == d.Size && Sum(b) == d.Digest }

type Manifest struct {
	SchemaVersion int          `json:"schemaVersion"`
	MediaType     string       `json:"mediaType"`
	Config        Descriptor   `json:"config"`
	Layers        []Descriptor `json:"layers"`
}

func ParseManifest(data []byte, pin string) (Manifest, error) {
	var m Manifest
	if len(data) > MaxMeta || !Digest(pin) || Sum(data) != pin || json.Unmarshal(data, &m) != nil ||
		m.SchemaVersion != 2 || (m.MediaType != OCI && m.MediaType != Schema2) ||
		!m.Config.valid(Config, DockerConfig) || m.Config.Size > MaxMeta || len(m.Layers) < 1 || len(m.Layers) > 128 {
		return Manifest{}, ErrImage
	}
	n := m.Config.Size
	for _, d := range m.Layers {
		n += d.Size
		if !d.valid(Raw, Gzip, DockerLayer) || n > MaxImage {
			return Manifest{}, ErrImage
		}
	}
	return m, nil
}

type Image struct {
	Manifest []byte
	Config   []byte
	Layers   [][]byte
}

type Pin struct {
	ID       string
	Manifest string
	Platform string
}

func (i Image) Pin(platform string) Pin {
	return Pin{ID: Sum(i.Config), Manifest: Sum(i.Manifest), Platform: platform}
}

// Verify both the transferred blobs and the uncompressed diff IDs. A
// compressed size bound alone would allow unbounded expansion on load.
func (i Image) Verify(p Pin) error {
	m, err := ParseManifest(i.Manifest, p.Manifest)
	if err != nil || m.Config.Digest != p.ID || !m.Config.Matches(i.Config) || len(i.Layers) != len(m.Layers) || !Platform(p.Platform) {
		return ErrImage
	}
	var config struct {
		OS, Architecture, Variant string
		RootFS                    struct {
			Type string
			IDs  []string `json:"diff_ids"`
		}
	}
	if json.Unmarshal(i.Config, &config) != nil || config.OS+"/"+config.Architecture != p.Platform ||
		(config.Variant != "" && !(config.Architecture == "arm64" && config.Variant == "v8")) ||
		config.RootFS.Type != "layers" || len(config.RootFS.IDs) != len(m.Layers) {
		return ErrImage
	}
	remaining := int64(MaxImage)
	for k, d := range m.Layers {
		b := i.Layers[k]
		if !d.Matches(b) {
			return ErrImage
		}
		var r io.Reader = bytes.NewReader(b)
		if d.MediaType != Raw {
			gz, e := gzip.NewReader(r)
			if e != nil {
				return ErrImage
			}
			defer gz.Close()
			r = gz
		}
		h := sha256.New()
		n, e := io.Copy(h, io.LimitReader(r, remaining+1))
		if e != nil || n < 1 || n > remaining || "sha256:"+hex.EncodeToString(h.Sum(nil)) != config.RootFS.IDs[k] {
			return ErrImage
		}
		remaining -= n
	}
	return nil
}
