package domain

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
)

const (
	// Limit the wire, the expanded tar and the aggregate layer payload
	// independently. Existing single-image streams keep their own limits.
	BundleLimit       int64 = 2 << 30
	MaxArchiveEntries       = 128
)

type ArchiveEntry struct {
	Image Image
	Pin   Pin
	// Untrusted, display-only Docker-save metadata. Never passed to Docker.
	Tags []string
}

type ArchiveBundle struct {
	Entries []ArchiveEntry
	Bytes   int64
	Digest  string
	Gzip    bool
	owner   Image
}

// All entries share one encrypted backing file. Close the bundle once after
// reading the selected entries. Images must not outlive their bundle.
func (b *ArchiveBundle) Close() error { return b.owner.Close() }

// Check the same aggregate bounds on the download side, before sending
// headers. Each original tagless tar length is checked by the caller.
func CheckArchiveBundle(ctx context.Context, entries []ArchiveEntry) error {
	if len(entries) < 1 || len(entries) > MaxArchiveEntries {
		return ErrImage
	}
	remaining := BundleLimit
	seen, files := map[string]bool{}, map[string]bool{}
	rows := make([]row, 0, len(entries))
	for _, item := range entries {
		p := item.Pin
		if seen[p.ID] || item.Image.verify(ctx, p, &remaining) != nil {
			return ErrImage
		}
		seen[p.ID] = true
		m, err := ParseManifest(item.Image.Manifest, p.Manifest)
		if err != nil {
			return ErrImage
		}
		files[p.Manifest], files[p.ID] = true, true
		r := row{Config: blobName(p.ID), RepoTags: []string{}}
		for _, d := range m.Layers {
			files[d.Digest] = true
			r.Layers = append(r.Layers, blobName(d.Digest))
		}
		rows = append(rows, r)
	}
	data, err := json.Marshal(rows)
	if len(files)+3 > 1024 || err != nil || len(data) > MaxMeta {
		return ErrImage
	}
	return nil
}

func StageArchiveBundle(ctx context.Context, src io.Reader) (*ArchiveBundle, error) {
	return stageArchiveBundle(ctx, src, BundleLimit)
}

func stageArchiveBundle(ctx context.Context, src io.Reader, limit int64) (*ArchiveBundle, error) {
	s, err := newLayers()
	if err != nil {
		return nil, err
	}
	result := &ArchiveBundle{owner: Image{staged: s}}
	keep := false
	defer func() {
		if !keep {
			result.Close()
		}
	}()
	h := sha256.New()
	wire := &io.LimitedReader{R: cancellable{ctx, src}, N: limit + 1}
	input := bufio.NewReader(io.TeeReader(wire, h))
	magic, err := input.Peek(2)
	if err != nil {
		return nil, ErrImage
	}
	var payload io.Reader = input
	if bytes.Equal(magic, []byte{0x1f, 0x8b}) {
		gz, err := gzip.NewReader(input)
		if err != nil {
			return nil, ErrImage
		}
		defer gz.Close()
		gz.Multistream(false)
		payload = gz
		result.Gzip = true
	}
	expanded := &io.LimitedReader{R: cancellable{ctx, payload}, N: limit + 1}
	files, entries, err := s.readDockerSave(ctx, expanded, MaxArchiveEntries)
	if err != nil || expanded.N < 1 {
		return nil, ErrImage
	}
	// Consume through the gzip footer. Extra members or unverified bytes
	// cannot be appended after the first stream.
	if _, err = input.Peek(1); err != io.EOF || wire.N < 1 {
		return nil, ErrImage
	}
	result.Bytes = limit + 1 - wire.N
	result.Digest = "sha256:" + hex.EncodeToString(h.Sum(nil))
	seen := map[string]bool{}
	layerBudget, storedBudget := limit, limit
	for _, entry := range entries {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		// Bound the total even if multiple rows point at the same large layer.
		for _, name := range append(entry.Layers, entry.Config) {
			v, ok := files[name]
			if !ok || v.descriptor.Size > storedBudget {
				return nil, ErrImage
			}
			storedBudget -= v.descriptor.Size
		}
		img := Image{staged: &stagedLayers{file: s.file, box: s.box}}
		if img.loadRow(ctx, files, entry, "") != nil {
			return nil, ErrImage
		}
		var meta struct{ OS, Architecture string }
		if json.Unmarshal(img.Config, &meta) != nil {
			return nil, ErrImage
		}
		p := img.Pin(meta.OS + "/" + meta.Architecture)
		if seen[p.ID] || img.verify(ctx, p, &layerBudget) != nil {
			return nil, ErrImage
		}
		seen[p.ID] = true
		result.Entries = append(result.Entries, ArchiveEntry{Image: img, Pin: p, Tags: entry.RepoTags})
	}
	keep = true
	return result, nil
}
