package engine

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/url"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

type ImageInfo struct {
	RootFS                        struct{ Layers []string }
	Size                          int64
	Created                       string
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
	return c.downloadImage(ctx, id, false)
}

func (c *Client) downloadImage(ctx context.Context, id string, snapshot bool) (domain.Image, error) {
	if _, err := c.InspectImage(ctx, id); err != nil {
		return domain.Image{}, err
	}
	os, arch, _ := strings.Cut(c.host.Platform, "/")
	platform, _ := json.Marshal(map[string]string{"os": os, "architecture": arch})
	resp, err := c.requestBody(ctx, "GET", "/images/"+id+"/get?platform="+url.QueryEscape(string(platform)), "", nil)
	if err != nil {
		return domain.Image{}, err
	}
	defer resp.Body.Close()
	if !snapshot {
		return domain.StageArchive(ctx, resp.Body, id, c.host.Platform)
	}
	// A volume snapshot embeds an inline image in the legacy bundle.
	data, err := io.ReadAll(io.LimitReader(resp.Body, domain.ArchiveLimit+1))
	if err != nil {
		return domain.Image{}, ErrReply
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
	if err := img.VerifyContext(ctx, p); err != nil {
		return err
	}
	b, err := c.sendTar(ctx, "/images/load?quiet=1", func(dst io.Writer) error { return img.WriteArchive(ctx, dst, p) })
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

// Executable can be reopened without holding a SQL transaction or the
// whole file in memory. The platform verifies the artifact before sending
// anything to Docker, then checks the actual tar payload a second time.
type Executable struct {
	Size  int64
	Write func(context.Context, io.Writer) error
}

type counter struct{ n int64 }

func (w *counter) Write(p []byte) (int, error) { w.n += int64(len(p)); return len(p), nil }

func (f Executable) copyTo(ctx context.Context, dst io.Writer, sha string) error {
	h := sha256.New()
	count := new(counter)
	if f.Write == nil || f.Size < 1 {
		return domain.ErrImage
	}
	if err := f.Write(ctx, io.MultiWriter(dst, h, count)); err != nil {
		return err
	}
	if count.n != f.Size || "sha256:"+hex.EncodeToString(h.Sum(nil)) != sha {
		return domain.ErrImage
	}
	return nil
}

func (f Executable) pack(ctx context.Context, dst io.Writer, sha string) error {
	tw := tar.NewWriter(dst)
	if err := domain.WriteFile(tw, "Dockerfile", []byte(recipe), 0600); err != nil {
		return err
	}
	if err := tw.WriteHeader(&tar.Header{Name: "app", Mode: 0555, Size: f.Size, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	if err := f.copyTo(ctx, tw, sha); err != nil {
		return err
	}
	return tw.Close()
}

func (c *Client) sendTar(ctx context.Context, route string, write func(io.Writer) error) ([]byte, error) {
	rd, wr := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := write(wr)
		_ = wr.CloseWithError(err)
		done <- err
	}()
	b, err := c.requestStream(ctx, "POST", route, "application/x-tar", rd, domain.MaxMeta)
	_ = rd.Close()
	if packErr := <-done; err == nil && packErr != nil {
		err = domain.ErrImage
	}
	return b, err
}

func (c *Client) Build(ctx context.Context, artifact Executable, sha, platform string) (string, error) {
	if platform != c.host.Platform || !domain.Digest(sha) || artifact.copyTo(ctx, io.Discard, sha) != nil {
		return "", domain.ErrImage
	}
	b, err := c.sendTar(ctx, "/build?version=1&networkmode=none&forcerm=1&platform="+url.QueryEscape(platform), func(dst io.Writer) error { return artifact.pack(ctx, dst, sha) })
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
