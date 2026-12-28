package registry

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Tags always constructs a fresh path under the pinned repository. A registry's
// Link header may point elsewhere and never becomes a request destination.
func (c *Client) Tags(ctx context.Context, secret []byte, after string) ([]string, string, error) {
	if after != "" && !ValidTag(after) {
		return nil, "", ErrRegistry
	}
	path := c.prefix + "tags/list?n=51"
	if after != "" {
		path += "&last=" + after
	}
	h, b, err := c.request(ctx, secret, http.MethodGet, path, "", nil, http.StatusOK, domain.MaxMeta)
	if err != nil {
		return nil, "", err
	}
	var p struct {
		Name string   `json:"name"`
		Tags []string `json:"tags"`
	}
	if json.Unmarshal(b, &p) != nil || p.Name != strings.TrimSuffix(strings.TrimPrefix(c.prefix, "/v2/"), "/") {
		return nil, "", ErrRegistry
	}
	tags := []string{}
	seen := make(map[string]bool)
	for _, tag := range p.Tags {
		if !ValidTag(tag) || seen[tag] || tag == after {
			return nil, "", ErrRegistry
		}
		seen[tag] = true
		if len(tags) == 50 {
			return tags, tags[len(tags)-1], nil
		}
		tags = append(tags, tag)
	}
	if len(tags) > 0 && h.Get("Link") != "" {
		return tags, tags[len(tags)-1], nil
	}
	return tags, "", nil
}

// Platform inspects the verified manifest and its small pinned config only.
// Browsing a project's registry never fetches layers or accesses a Docker daemon.
func (c *Client) Platform(ctx context.Context, secret []byte, digest string) (string, error) {
	pin, err := c.Describe(ctx, secret, digest)
	return pin.Platform, err
}

// Describe binds both the immutable registry manifest and the daemon's
// config digest before trusting a platform or simulating a tag replacement.
func (c *Client) Describe(ctx context.Context, secret []byte, digest string) (domain.Pin, error) {
	if !domain.Digest(digest) {
		return domain.Pin{}, ErrRegistry
	}
	h, raw, err := c.request(ctx, secret, http.MethodGet, c.prefix+"manifests/"+digest, "", nil, http.StatusOK, domain.MaxMeta)
	if err != nil || h.Get("Docker-Content-Digest") != digest {
		return domain.Pin{}, ErrRegistry
	}
	manifest, err := domain.ParseManifest(raw, digest)
	if err != nil {
		return domain.Pin{}, ErrRegistry
	}
	_, config, err := c.request(ctx, secret, http.MethodGet, c.prefix+"blobs/"+manifest.Config.Digest, "", nil, http.StatusOK, manifest.Config.Size)
	var meta struct {
		OS      string `json:"os"`
		Arch    string `json:"architecture"`
		Variant string `json:"variant"`
	}
	if err != nil || !manifest.Config.Matches(config) || json.Unmarshal(config, &meta) != nil {
		return domain.Pin{}, ErrRegistry
	}
	platform := meta.OS + "/" + meta.Arch
	if !domain.Platform(platform) || meta.Variant != "" && !(platform == "linux/arm64" && meta.Variant == "v8") {
		return domain.Pin{}, ErrRegistry
	}
	return domain.Pin{ID: manifest.Config.Digest, Manifest: digest, Platform: platform}, nil
}
