// Package domain defines the portable data formats. Both config and
// manifest digests are pinned across different Engine image stores.
package domain

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
)

const (
	// MaxImage applies only to inline application snapshots.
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
	return slices.Contains(kinds, d.MediaType) && len(d.URLs) == 0 && Digest(d.Digest) && d.Size > 0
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
	for _, d := range m.Layers {
		if !d.valid(Raw, Gzip, DockerLayer) {
			return Manifest{}, ErrImage
		}
	}
	return m, nil
}

type Image struct {
	Manifest []byte
	Config   []byte
	Layers   [][]byte
	staged   *stagedLayers
}

type Pin struct {
	ID       string
	Manifest string
	Platform string
}

func (i Image) Pin(platform string) Pin {
	return Pin{ID: Sum(i.Config), Manifest: Sum(i.Manifest), Platform: platform}
}

// Verify both the transferred blobs and the uncompressed diff IDs. The
// in-memory application snapshot format retains its independent limits.
func (i Image) Verify(p Pin) error { return i.VerifyContext(context.Background(), p) }

func (i Image) layer(ctx context.Context, k int) (io.Reader, int64) {
	if i.staged == nil {
		return bytes.NewReader(i.Layers[k]), int64(len(i.Layers[k]))
	}
	v := i.staged.layers[k]
	return i.staged.open(ctx, v), v.descriptor.Size
}
func (i Image) VerifyContext(ctx context.Context, p Pin) error {
	return i.verify(ctx, p, nil)
}

// Offline collections bound the expanded layer bytes across the entire
// selection, including repeated references to a shared compressed layer.
func (i Image) verify(ctx context.Context, p Pin, remaining *int64) error {
	m, err := ParseManifest(i.Manifest, p.Manifest)
	n := len(i.Layers)
	if i.staged != nil {
		if i.staged.file == nil || n != 0 {
			return ErrImage
		}
		n = len(i.staged.layers)
	}
	if err != nil || m.Config.Digest != p.ID || !m.Config.Matches(i.Config) || n != len(m.Layers) || !Platform(p.Platform) {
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
	wire, plain := int64(MaxImage)-m.Config.Size, int64(MaxImage)
	for k, d := range m.Layers {
		r, size := i.layer(ctx, k)
		if d.Size != size || i.staged == nil && size > wire {
			return ErrImage
		}
		stored := sha256.New()
		r = io.TeeReader(r, stored)
		var gz *gzip.Reader
		if d.MediaType != Raw {
			var e error
			gz, e = gzip.NewReader(r)
			if e != nil {
				return ErrImage
			}
			r = gz
		}
		if i.staged == nil {
			r = io.LimitReader(r, plain+1)
		}
		if remaining != nil {
			r = io.LimitReader(r, *remaining+1)
		}
		expanded := sha256.New()
		count, e := io.Copy(expanded, cancellable{ctx, r})
		if gz != nil {
			_ = gz.Close()
		}
		if e != nil || count < 1 || i.staged == nil && count > plain || "sha256:"+hex.EncodeToString(stored.Sum(nil)) != d.Digest ||
			"sha256:"+hex.EncodeToString(expanded.Sum(nil)) != config.RootFS.IDs[k] {
			return ErrImage
		}
		if i.staged == nil {
			wire -= size
			plain -= count
		}
		if remaining != nil {
			*remaining -= count
			if *remaining < 0 {
				return ErrImage
			}
		}
	}
	return ctx.Err()
}

type cancellable struct {
	ctx context.Context
	r   io.Reader
}

func (r cancellable) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

// VisitBlobs supplies a fresh reader per verified object in manifest order.
func (i Image) VisitBlobs(ctx context.Context, p Pin, visit func(Descriptor, io.Reader) error) error {
	if err := i.VerifyContext(ctx, p); err != nil {
		return err
	}
	m, err := ParseManifest(i.Manifest, p.Manifest)
	if err != nil {
		return err
	}
	if err = visit(m.Config, bytes.NewReader(i.Config)); err != nil {
		return err
	}
	for k, d := range m.Layers {
		r, _ := i.layer(ctx, k)
		if err = visit(d, r); err != nil {
			return err
		}
	}
	return ctx.Err()
}
