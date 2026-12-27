// Package registry implements single-platform, digest-pinned Distribution v2
// transfers. The address, repository, username and trust roots are policy.
// The password exists only within the calling vault consumer.
package registry

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/egress"
)

var (
	ErrRegistry = errors.New("registry request refused or unverified")
	repository  = regexp.MustCompile(`^[a-z0-9]+(?:[._/-][a-z0-9]+)*$`)
	tag         = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)
	upload      = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
)

type Server struct {
	Host, Repository, Username string
	CA                         []byte
	// Console entries use the egress guard. Environment entries retain their
	// installation-specific trust and network setup.
	Managed   bool
	PrivateIP string
}

type Client struct {
	origin       *url.URL
	prefix, user string
	client       *http.Client
	guard        func(context.Context) error
}

func Open(s Server, guard func(context.Context) error) (*Client, error) {
	u, err := url.Parse("https://" + s.Host)
	if err != nil || u.Host != s.Host || u.User != nil || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" ||
		!repository.MatchString(s.Repository) || len(s.Repository) > 255 || (len(s.Username) == 0 && !s.Managed) || len(s.Username) > 256 ||
		strings.ContainsAny(s.Username, ":\r\n\x00") || guard == nil {
		return nil, ErrRegistry
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if s.CA != nil {
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(s.CA) {
			return nil, ErrRegistry
		}
	}
	transport := &http.Transport{TLSClientConfig: cfg, DisableCompression: true, IdleConnTimeout: 15 * time.Second, MaxResponseHeaderBytes: 32768}
	if s.Managed {
		d := egress.Dialer{}
		if s.PrivateIP != "" {
			ip, err := netip.ParseAddr(s.PrivateIP)
			if err != nil || !ip.Is4() || !ip.IsPrivate() {
				return nil, ErrRegistry
			}
			d.Allowed = []netip.Prefix{netip.PrefixFrom(ip, 32)}
		}
		transport.DialContext = d.DialContext
	}
	return &Client{origin: u, prefix: "/v2/" + s.Repository + "/", user: s.Username, guard: guard, client: &http.Client{
		Transport: transport,
		Timeout:   2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (c *Client) Close() { c.client.CloseIdleConnections() }

// Never return raw network errors, upload URLs, auth challenges or bodies.
func (c *Client) open(ctx context.Context, password []byte, method, path, mime string, body io.Reader, size int64, status int) (*http.Response, error) {
	resp, err := c.send(ctx, password, method, path, mime, body, size)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != status {
		resp.Body.Close()
		return nil, ErrRegistry
	}
	return resp, nil
}

func (c *Client) send(ctx context.Context, password []byte, method, path, mime string, body io.Reader, size int64) (*http.Response, error) {
	if (len(password) == 0) != (c.user == "") || c.user == "" && method != http.MethodGet || len(password) > 65536 || !strings.HasPrefix(path, "/v2/") {
		return nil, ErrRegistry
	}
	req, err := http.NewRequestWithContext(ctx, method, c.origin.String()+path, body)
	if err != nil || req.URL.Host != c.origin.Host {
		return nil, ErrRegistry
	}
	if size > 0 {
		req.ContentLength = size
	}
	req.Header.Set("Accept", domain.OCI+", "+domain.Schema2+", application/octet-stream")
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	if err = c.guard(ctx); err != nil {
		return nil, err
	}
	if c.user != "" {
		req.SetBasicAuth(c.user, string(password))
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, ErrRegistry
	}
	return resp, nil
}
func (c *Client) exchange(ctx context.Context, password []byte, method, path, mime string, body io.Reader, size int64, status int, limit int64) (http.Header, []byte, error) {
	resp, err := c.open(ctx, password, method, path, mime, body, size, status)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return nil, nil, ErrRegistry
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, nil, ErrRegistry
	}
	return resp.Header, data, nil
}

func (c *Client) request(ctx context.Context, password []byte, method, path, mime string, b []byte, status int, limit int64) (http.Header, []byte, error) {
	return c.exchange(ctx, password, method, path, mime, bytes.NewReader(b), int64(len(b)), status, limit)
}

func (c *Client) Login(ctx context.Context, password []byte) error {
	_, _, err := c.request(ctx, password, "GET", "/v2/", "", nil, http.StatusOK, 4096)
	return err
}

// Resolution is only for preview. Execution always GETs by immutable digest.
func (c *Client) Resolve(ctx context.Context, password []byte, ref string) (string, error) {
	pin, err := c.ResolveOptional(ctx, password, ref)
	if err == nil && pin == "" {
		return "", ErrRegistry
	}
	return pin, err
}

// ResolveOptional distinguishes a verified missing tag from every other
// failure, so that a denied read can never authorize replacement.
func (c *Client) ResolveOptional(ctx context.Context, password []byte, ref string) (string, error) {
	if !ValidTag(ref) {
		return "", ErrRegistry
	}
	resp, err := c.send(ctx, password, "GET", c.prefix+"manifests/"+ref, "", nil, 0)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if resp.StatusCode != http.StatusOK || resp.ContentLength > domain.MaxMeta {
		return "", ErrRegistry
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, domain.MaxMeta+1))
	if err != nil {
		return "", ErrRegistry
	}
	pin := resp.Header.Get("Docker-Content-Digest")
	if _, err := domain.ParseManifest(data, pin); err != nil {
		return "", ErrRegistry
	}
	return pin, nil
}

func (c *Client) Pull(ctx context.Context, password []byte, pin, platform string) (domain.Image, error) {
	if !domain.Digest(pin) || !domain.Platform(platform) {
		return domain.Image{}, ErrRegistry
	}
	h, data, err := c.request(ctx, password, "GET", c.prefix+"manifests/"+pin, "", nil, http.StatusOK, domain.MaxMeta)
	if err != nil {
		return domain.Image{}, err
	}
	_, err = domain.ParseManifest(data, pin)
	if err != nil || h.Get("Docker-Content-Digest") != pin {
		return domain.Image{}, ErrRegistry
	}
	img, err := domain.StageRegistry(ctx, data, pin, platform, func(d domain.Descriptor) (io.ReadCloser, error) {
		resp, e := c.open(ctx, password, "GET", c.prefix+"blobs/"+d.Digest, "", nil, 0, http.StatusOK)
		if e != nil {
			return nil, e
		}
		if resp.ContentLength >= 0 && resp.ContentLength != d.Size {
			resp.Body.Close()
			return nil, ErrRegistry
		}
		return resp.Body, nil
	})
	if err != nil {
		return domain.Image{}, ErrRegistry
	}
	return img, nil
}

// Accept only the current repository's same-origin upload session. The
// location can carry server state, never an alternate credential recipient.
func (c *Client) location(value, digest string) (string, error) {
	u, err := c.origin.Parse(value)
	dir := c.prefix + "blobs/uploads/"
	if err != nil || u.Scheme != "https" || u.Host != c.origin.Host || u.User != nil || u.Fragment != "" || u.RawPath != "" ||
		!strings.HasPrefix(u.Path, dir) || !upload.MatchString(strings.TrimPrefix(u.Path, dir)) || len(u.RawQuery) > 4096 {
		return "", ErrRegistry
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || q.Has("digest") {
		return "", ErrRegistry
	}
	q.Set("digest", digest)
	return u.Path + "?" + q.Encode(), nil
}

func (c *Client) pushBlob(ctx context.Context, password []byte, d domain.Descriptor, src io.Reader) error {
	h, _, err := c.request(ctx, password, "POST", c.prefix+"blobs/uploads/", "application/octet-stream", nil, http.StatusAccepted, 4096)
	if err != nil {
		return err
	}
	digest := d.Digest
	loc, err := c.location(h.Get("Location"), digest)
	if err != nil {
		return err
	}
	h, _, err = c.exchange(ctx, password, "PUT", loc, "application/octet-stream", src, d.Size, http.StatusCreated, 4096)
	if err != nil || h.Get("Docker-Content-Digest") != digest {
		return ErrRegistry
	}
	return nil
}

func (c *Client) Push(ctx context.Context, password []byte, ref string, img domain.Image, p domain.Pin) error {
	return c.push(ctx, password, ref, img, p, nil)
}

// PushChecked also verifies the approved destination after uploading blobs.
// An empty previous digest requires the tag to remain absent.
func (c *Client) PushChecked(ctx context.Context, password []byte, ref string, img domain.Image, p domain.Pin, previous string) error {
	if previous != "" && !domain.Digest(previous) {
		return ErrRegistry
	}
	return c.push(ctx, password, ref, img, p, &previous)
}

func (c *Client) push(ctx context.Context, password []byte, ref string, img domain.Image, p domain.Pin, previous *string) error {
	if !ValidTag(ref) {
		return ErrRegistry
	}
	if err := img.VisitBlobs(ctx, p, func(d domain.Descriptor, r io.Reader) error {
		return c.pushBlob(ctx, password, d, r)
	}); err != nil {
		return ErrRegistry
	}
	m, err := domain.ParseManifest(img.Manifest, p.Manifest)
	if err != nil {
		return ErrRegistry
	}
	if previous != nil {
		live, err := c.ResolveOptional(ctx, password, ref)
		if err != nil || live != *previous {
			return ErrRegistry
		}
	}
	h, _, err := c.request(ctx, password, "PUT", c.prefix+"manifests/"+ref, m.MediaType, img.Manifest, http.StatusCreated, 4096)
	if err != nil || h.Get("Docker-Content-Digest") != p.Manifest {
		return ErrRegistry
	}
	actual, err := c.Resolve(ctx, password, ref)
	if err != nil || actual != p.Manifest {
		return ErrRegistry
	}
	return nil
}

func ValidTag(s string) bool { return tag.MatchString(s) }
