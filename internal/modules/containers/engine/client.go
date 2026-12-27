// Package engine talks to one server-selected Docker Unix socket through a
// caller-owned connection. It never consults the local Docker environment.
package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

var (
	ErrEndpoint = errors.New("engine unavailable or unexpected identity")
	ErrMissing  = errors.New("engine object absent")
	ErrReply    = errors.New("engine operation unconfirmed")
)

const base = "http://docker/v1.48"

type Dial func(context.Context, string, string) (net.Conn, error)
type Guard func(context.Context) error

type Identity struct{ ID, Platform string }

type Client struct {
	host  Identity
	http  *http.Client
	guard Guard
}

func ValidSocket(socket string) bool {
	return path.IsAbs(socket) && path.Clean(socket) == socket && strings.HasSuffix(socket, ".sock") && len(socket) <= 107 && !strings.ContainsAny(socket, "?#\x00\r\n")
}

func Open(ctx context.Context, socket string, dial Dial, expected Identity, guard Guard) (*Client, error) {
	if !ValidSocket(socket) || dial == nil || expected.ID == "" || !domain.Platform(expected.Platform) || guard == nil {
		return nil, ErrEndpoint
	}
	c := newClient(socket, dial, expected, guard)
	if err := c.check(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func newClient(socket string, dial Dial, expected Identity, guard Guard) *Client {
	tr := &http.Transport{
		DialContext:        func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx, "unix", socket) },
		DisableCompression: true, MaxIdleConnsPerHost: 1, IdleConnTimeout: 15 * time.Second,
	}
	return &Client{host: expected, guard: guard, http: &http.Client{
		Transport: tr, Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *Client) Close()             { c.http.CloseIdleConnections() }
func (c *Client) Identity() Identity { return c.host }

func (c *Client) check(ctx context.Context) error {
	id, err := c.identify(ctx)
	if err != nil || id != c.host {
		return ErrEndpoint
	}
	return nil
}

// Discover uses the same fixed Engine endpoint as Open. It never mutates the daemon.
func Discover(ctx context.Context, dial Dial) (Identity, error) {
	return DiscoverSocket(ctx, dial, "/var/run/docker.sock")
}

func DiscoverSocket(ctx context.Context, dial Dial, socket string) (Identity, error) {
	if !ValidSocket(socket) {
		return Identity{}, ErrEndpoint
	}
	c := newClient(socket, dial, Identity{}, nil)
	defer c.Close()
	return c.identify(ctx)
}

func (c *Client) identify(ctx context.Context) (Identity, error) {
	var info struct{ ID, OSType, Architecture string }
	if c.read(ctx, "/info", &info) != nil {
		return Identity{}, ErrEndpoint
	}
	switch info.Architecture {
	case "x86_64":
		info.Architecture = "amd64"
	case "aarch64":
		info.Architecture = "arm64"
	}
	return Identity{ID: info.ID, Platform: info.OSType + "/" + info.Architecture}, nil
}

// All mutating requests check both the live daemon and caller's admission.
// Neither raw response bodies nor transport errors cross this boundary.
func (c *Client) request(ctx context.Context, method, route, mime string, body []byte, limit int64) ([]byte, error) {
	return c.requestStream(ctx, method, route, mime, bytes.NewReader(body), limit)
}

func (c *Client) requestBody(ctx context.Context, method, route, mime string, body io.Reader) (*http.Response, error) {
	if method != "GET" {
		if err := c.check(ctx); err != nil {
			return nil, err
		}
		if err := c.guard(ctx); err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, base+route, body)
	if err != nil {
		return nil, ErrReply
	}
	if mime != "" {
		req.Header.Set("Content-Type", mime)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ErrReply
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, ErrMissing
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, ErrReply
	}
	return resp, nil
}
func (c *Client) requestStream(ctx context.Context, method, route, mime string, body io.Reader, limit int64) ([]byte, error) {
	resp, err := c.requestBody(ctx, method, route, mime, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > limit {
		return nil, ErrReply
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, ErrReply
	}
	return b, nil
}
func (c *Client) read(ctx context.Context, route string, out any) error {
	b, err := c.request(ctx, "GET", route, "", nil, 4*domain.MaxMeta)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return ErrReply
	}
	return nil
}

func (c *Client) change(ctx context.Context, method, route string, in, out any) error {
	var b []byte
	var err error
	if in != nil {
		b, err = json.Marshal(in)
		if err != nil {
			return ErrReply
		}
	}
	reply, err := c.request(ctx, method, route, "application/json", b, domain.MaxMeta)
	if err != nil {
		return err
	}
	if out != nil && json.Unmarshal(reply, out) != nil {
		return ErrReply
	}
	return nil
}
