// Package terminal implements the Matrestra device client without importing
// server packages. The owner provides a private key and a trusted transport.
// Only the non-secret identity reference should be kept between processes.
package terminal

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

type Transport func(context.Context, []byte) (device.Response, error)

type outboundKey struct{}

// Outbound exposes the current request to a terminal's trusted transport for
// topic selection and correlation. The receiver still authenticates the JWS.
func Outbound(ctx context.Context) (device.Request, bool) {
	q, ok := ctx.Value(outboundKey{}).(device.Request)
	return q, ok
}

type Identity struct {
	ID                     string
	KeyVersion, Capability int64
}

type Client struct {
	mu                    sync.Mutex
	identity              Identity
	key                   ed25519.PrivateKey
	send                  Transport
	now                   func() time.Time
	session               string
	generation, idleUntil int64
	grace, offline        bool
	lastClock             int64
	windows               map[string]graceWindow
}

type Rejection struct{ Code device.Code }

func (e Rejection) Error() string { return "device request rejected: " + string(e.Code) }

var ErrSession = errors.New("device authentication required")

func New(id Identity, key ed25519.PrivateKey, send Transport, now func() time.Time) (*Client, error) {
	if len(key) != ed25519.PrivateKeySize || id.KeyVersion < 1 || id.Capability < 1 || send == nil {
		return nil, device.ErrInvalid
	}
	private := ed25519.NewKeyFromSeed(key.Seed())
	if subtle.ConstantTimeCompare(private, key) != 1 {
		return nil, device.ErrInvalid
	}
	if now == nil {
		now = time.Now
	}
	return &Client{key: private, identity: id, send: send, now: now}, nil
}
func (c *Client) PublicKey() string {
	return base64.RawURLEncoding.EncodeToString(c.key.Public().(ed25519.PublicKey))
}
func (c *Client) Identity() Identity     { c.mu.Lock(); defer c.mu.Unlock(); return c.identity }
func (c *Client) SessionDeadline() int64 { c.mu.Lock(); defer c.mu.Unlock(); return c.idleUntil }
func (c *Client) clear() {
	c.session = ""
	c.generation, c.idleUntil = 0, 0
	c.forget()
}

func (c *Client) call(ctx context.Context, kid, op string, body any, generation int64, session string) (device.Response, error) {
	q := device.NewRequest(c.now(), op, c.identity.Capability, c.identity.KeyVersion)
	q.Generation, q.Session = generation, session
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return device.Response{}, device.ErrInvalid
		}
		q.Body = data
	}
	packet, err := device.Sign(c.key, kid, q)
	if err != nil {
		return device.Response{}, err
	}
	defer clear(packet)
	ctx, cancel := context.WithTimeout(ctx, device.RequestTimeout)
	defer cancel()
	ctx = context.WithValue(ctx, outboundKey{}, q)
	res, err := c.send(context.WithValue(ctx, responseLimit{}, device.Limit(op)), packet)
	if err != nil {
		return device.Response{}, err
	}
	if !res.Valid() || res.Correlation != "" && res.Correlation != q.ID {
		return device.Response{}, device.ErrInvalid
	}
	if res.Code != device.OK {
		if res.Code == device.Denied {
			c.clear()
		}
		return device.Response{}, Rejection{res.Code}
	}
	if res.Correlation != q.ID || res.KeyVersion != q.KeyVersion ||
		c.identity.ID != "" && res.DeviceID != c.identity.ID {
		return device.Response{}, device.ErrInvalid
	}
	return res, nil
}

func (c *Client) Enroll(ctx context.Context, input device.Enrollment) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forget()
	kid, err := device.KeyID(input.Code)
	if err != nil {
		return "", err
	}
	r, err := c.call(ctx, kid, "enroll", input, 0, "")
	if err != nil {
		return "", err
	}
	if r.Session != "" || len(r.Body) != 0 {
		return "", device.ErrInvalid
	}
	c.clear()
	c.identity.ID = r.DeviceID
	return r.State, nil
}

// Connect always proves possession over a fresh generation-bound challenge.
// It does not restore a previous session or acquire a commercial seat.
func (c *Client) Connect(ctx context.Context) error {
	return c.connect(ctx, device.Connect{}, 0)
}

// ConnectServer requires a server node with no live session. After a
// transport outage pass the last known generation to respect intervening
// administrative disconnects. A deliberate fresh start uses zero.
func (c *Client) ConnectServer(ctx context.Context, previous int64) error {
	return c.ConnectNode(ctx, previous, NodeOptions{})
}

type NodeOptions struct {
	Metrics     bool
	Diagnostics bool
}

// ConnectNode advertises the locally enabled services for this generation.
func (c *Client) ConnectNode(ctx context.Context, previous int64, options NodeOptions) error {
	return c.connect(ctx, device.Connect{ExclusiveServer: true, Metrics: options.Metrics, Diagnostics: options.Diagnostics}, previous)
}

func (c *Client) Generation() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

func (c *Client) connect(ctx context.Context, input device.Connect, previous int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.clear()
	if c.identity.ID == "" {
		return ErrSession
	}
	kid := "device." + c.identity.ID
	probe, err := c.call(ctx, kid, "probe", nil, 0, "")
	if err != nil {
		return err
	}
	var challenge device.Challenge
	if probe.Session != "" || probe.State != "active" || device.Decode(probe.Body, &challenge) != nil || challenge.Nonce == "" || challenge.ExpiresAt <= c.now().UnixMilli() {
		return device.ErrInvalid
	}
	if previous != 0 && probe.Generation != previous {
		return Rejection{device.Denied}
	}
	input.Nonce = challenge.Nonce
	res, err := c.call(ctx, kid, "connect", input, probe.Generation, "")
	if err != nil {
		return err
	}
	if res.State != "active" || len(res.Body) != 0 || res.Generation != probe.Generation+1 || res.Session == "" || res.IdleUntil <= c.now().UnixMilli() {
		return device.ErrInvalid
	}
	c.generation, c.session, c.idleUntil = res.Generation, res.Session, res.IdleUntil
	return nil
}

func (c *Client) Renew(ctx context.Context) error      { return c.invoke(ctx, "renew", nil, nil) }
func (c *Client) Disconnect(ctx context.Context) error { return c.invoke(ctx, "disconnect", nil, nil) }

// Invoke sends one application message. The caller retains its business
// idempotency key across retries. Each invocation signs a new message ID.
// A successful generic subscription read discards offline grants. Use
// Subscription to preserve grants still covered by the current seat.
func (c *Client) Invoke(ctx context.Context, op string, in, out any) error {
	switch op {
	case "probe", "connect", "enroll", "renew", "disconnect":
		return device.ErrInvalid
	}
	return c.invoke(ctx, op, in, out)
}

func (c *Client) invoke(ctx context.Context, op string, in, out any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Only the typed heartbeat may grant local capability. A generic
	// activation or heartbeat can replace the caller's current grant.
	if op == "activate" || op == "heartbeat" {
		c.forget()
	}
	err := c.invokeLocked(ctx, op, in, out)
	if op == "subscription" && err == nil {
		// The caller may have discarded the response by passing nil for out.
		c.forget()
	}
	return err
}

func (c *Client) invokeLocked(ctx context.Context, op string, in, out any) (result error) {
	defer func() {
		c.observe(c.now())
		if ctx.Err() == nil && errors.Is(result, context.DeadlineExceeded) {
			// The SDK's own request limit elapsed, not a caller cancellation.
			result = ErrTransport
		}
		switch {
		case ctx.Err() == nil && errors.Is(result, ErrTransport):
			c.offline = true
		case result != nil || c.offline:
			// A rejection fails closed. Recovery ends all old allowances,
			// even when the first successful message was a session renewal.
			c.forget()
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.session == "" || c.observe(c.now()) >= c.idleUntil {
		c.clear()
		return ErrSession
	}
	if op == "disconnect" {
		defer c.clear()
	}
	res, err := c.call(ctx, "device."+c.identity.ID, op, in, c.generation, c.session)
	if err != nil {
		return err
	}
	if res.State != "active" {
		return device.ErrInvalid
	}
	if op == "disconnect" {
		if res.Session != "" || res.Generation <= c.generation {
			return device.ErrInvalid
		}
		return nil
	}
	if res.Session != c.session || res.Generation != c.generation || res.IdleUntil <= c.now().UnixMilli() {
		return device.ErrInvalid
	}
	if out != nil && device.Decode(res.Body, out) != nil {
		return device.ErrInvalid
	}
	c.idleUntil = res.IdleUntil
	return nil
}
