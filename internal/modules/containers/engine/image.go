package engine

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

type ImageInfo struct {
	ID, OS, Architecture, Variant string
	RepoTags, RepoDigests         []string
	Config                        struct {
		domain.Runtime
		Volumes map[string]struct{}
	}
}

func (c *Client) InspectImage(ctx context.Context, id string) (ImageInfo, error) {
	var info ImageInfo
	if !domain.Digest(id) {
		return info, domain.ErrImage
	}
	if err := c.read(ctx, "/images/"+id+"/json", &info); err != nil {
		return info, err
	}
	if info.ID != id || info.OS+"/"+info.Architecture != c.host.Platform ||
		(info.Variant != "" && !(info.Architecture == "arm64" && info.Variant == "v8")) {
		return ImageInfo{}, domain.ErrImage
	}
	return info, nil
}

func (c *Client) Export(ctx context.Context, id string) (domain.Image, error) {
	if _, err := c.InspectImage(ctx, id); err != nil {
		return domain.Image{}, err
	}
	os, arch, _ := strings.Cut(c.host.Platform, "/")
	platform, _ := json.Marshal(map[string]string{"os": os, "architecture": arch})
	data, err := c.request(ctx, "GET", "/images/"+id+"/get?platform="+url.QueryEscape(string(platform)), "", nil, domain.ArchiveLimit)
	if err != nil {
		return domain.Image{}, err
	}
	return domain.ReadArchive(data, id, c.host.Platform)
}

// Build and load report failures inside a successful HTTP stream.
func progress(data []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	var id string
	for n := 0; ; n++ {
		var evt struct {
			Error       string
			ErrorDetail json.RawMessage
			Aux         struct{ ID string }
			Stream      string
		}
		err := dec.Decode(&evt)
		if err == io.EOF && n != 0 {
			return id, nil
		}
		if err != nil || evt.Error != "" || evt.ErrorDetail != nil || (evt.Stream == "" && evt.Aux.ID == "") {
			return "", ErrReply
		}
		if evt.Aux.ID != "" {
			if !domain.Digest(evt.Aux.ID) || id != "" {
				return "", ErrReply
			}
			id = evt.Aux.ID
		}
	}
}

func (c *Client) Import(ctx context.Context, img domain.Image, p domain.Pin) error {
	if c.host.Platform != p.Platform {
		return domain.ErrImage
	}
	data, err := img.Archive(p)
	if err != nil {
		return err
	}
	b, err := c.request(ctx, "POST", "/images/load?quiet=1", "application/x-tar", data, domain.MaxMeta)
	if err != nil {
		return err
	}
	if _, err = progress(b); err != nil {
		return err
	}
	_, err = c.LocalID(ctx, p)
	return err
}

// The artifact is an already verified executable for the selected platform.
// The fixed recipe cannot run project-provided build commands on this daemon.
const recipe = `FROM scratch
COPY app /app
HEALTHCHECK --interval=2s --timeout=1s --retries=3 CMD ["/app","health"]
ENTRYPOINT ["/app"]
`

func (c *Client) Build(ctx context.Context, artifact []byte, sha, platform string) (string, error) {
	if platform != c.host.Platform || len(artifact) == 0 || len(artifact) > 16<<20 || domain.Sum(artifact) != sha {
		return "", domain.ErrImage
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if domain.WriteFile(tw, "Dockerfile", []byte(recipe), 0600) != nil || domain.WriteFile(tw, "app", artifact, 0555) != nil || tw.Close() != nil {
		return "", domain.ErrImage
	}
	b, err := c.request(ctx, "POST", "/build?version=1&networkmode=none&forcerm=1&platform="+url.QueryEscape(platform), "application/x-tar", buf.Bytes(), domain.MaxMeta)
	if err != nil {
		return "", err
	}
	id, err := progress(b)
	if err != nil || !domain.Digest(id) {
		return "", ErrReply
	}
	if _, err = c.InspectImage(ctx, id); err != nil {
		return "", err
	}
	return id, nil
}

// LocalID only accepts the two cryptographically bound identities from a
// verified image. Containerd uses the manifest, classic storage the config.
func (c *Client) LocalID(ctx context.Context, p domain.Pin) (string, error) {
	if !domain.Digest(p.ID) || !domain.Digest(p.Manifest) || p.Platform != c.host.Platform {
		return "", domain.ErrImage
	}
	for _, id := range []string{p.ID, p.Manifest} {
		if _, err := c.InspectImage(ctx, id); err == nil {
			return id, nil
		} else if err != ErrMissing {
			return "", err
		}
	}
	return "", ErrMissing
}
