// Package transport opens a fresh, deadline-bound SSH connection for one
// authorized operation. No trust-on-first-use or persistent client pool.
package transport

import (
	"context"
	"errors"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
)

var (
	ErrNetwork  = errors.New("ssh transport unavailable")
	ErrHost     = errors.New("ssh host identity mismatch")
	ErrAuth     = errors.New("ssh authentication failed")
	errObserved = errors.New("host key observed")
)

type Identity struct {
	Algorithm   string
	Fingerprint string
}

type Target struct {
	Address string
	User    string
	Method  string
	Trusted Identity
}

func config(user string, callback ssh.HostKeyCallback) *ssh.ClientConfig {
	alg := ssh.SupportedAlgorithms()
	return &ssh.ClientConfig{User: user, HostKeyCallback: callback, HostKeyAlgorithms: alg.HostKeys, Config: ssh.Config{
		Ciphers: alg.Ciphers, KeyExchanges: alg.KeyExchanges, MACs: alg.MACs,
	}}
}

// Dialer lets a separate consumer supply its own outbound address policy
// while retaining the same host verification and authentication handling.
type Dialer func(context.Context, string, string) (net.Conn, error)

func (d Dialer) dial(ctx context.Context, address string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	if d == nil {
		d = (&net.Dialer{}).DialContext
	}
	conn, err := d(ctx, "tcp", address)
	if err != nil {
		return nil, ErrNetwork
	}
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			conn.Close()
			return nil, ErrNetwork
		}
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	c, ch, req, err := ssh.NewClientConn(conn, address, cfg)
	if err != nil {
		stop()
		conn.Close()
		return nil, err
	}
	return ssh.NewClient(c, ch, req), nil
}

// Observe deliberately aborts the handshake before user authentication.
func Observe(ctx context.Context, address string) (Identity, error) {
	return Dialer(nil).Observe(ctx, address)
}

func (d Dialer) Observe(ctx context.Context, address string) (Identity, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var seen Identity
	cfg := config("probe", func(_ string, _ net.Addr, key ssh.PublicKey) error {
		seen = Identity{Algorithm: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}
		return errObserved
	})
	client, err := d.dial(ctx, address, cfg)
	if client != nil {
		client.Close()
	}
	if ctx.Err() != nil {
		return Identity{}, ctx.Err()
	}
	if !errors.Is(err, errObserved) || seen.Fingerprint == "" {
		return Identity{}, ErrNetwork
	}
	return seen, nil
}

// Connect authenticates only after pin verification. The caller must
// authorize a concrete operation before entering this trusted callback.
func Connect(ctx context.Context, target Target, secret []byte, do func(*ssh.Client) error) (Identity, error) {
	return Dialer(nil).Connect(ctx, target, secret, do)
}

func (d Dialer) Connect(ctx context.Context, target Target, secret []byte, do func(*ssh.Client) error) (Identity, error) {
	if target.Trusted.Fingerprint == "" || target.Trusted.Algorithm == "" {
		return Identity{}, ErrHost
	}
	if len(secret) == 0 || do == nil {
		return Identity{}, ErrAuth
	}
	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	var seen Identity
	cfg := config(target.User, func(_ string, _ net.Addr, key ssh.PublicKey) error {
		current := Identity{Algorithm: key.Type(), Fingerprint: ssh.FingerprintSHA256(key)}
		if seen.Fingerprint == "" {
			seen = current
		}
		if current != target.Trusted {
			return ErrHost
		}
		return nil
	})
	switch target.Method {
	case "password":
		cfg.Auth = []ssh.AuthMethod{ssh.PasswordCallback(func() (string, error) { return string(secret), nil })}
	case "key":
		signer, err := ssh.ParsePrivateKey(secret)
		if err != nil {
			return Identity{}, ErrAuth
		}
		cfg.Auth = []ssh.AuthMethod{ssh.PublicKeys(signer)}
	default:
		return Identity{}, ErrAuth
	}
	client, err := d.dial(ctx, target.Address, cfg)
	if ctx.Err() != nil {
		if client != nil {
			client.Close()
		}
		return seen, ctx.Err()
	}
	if err != nil {
		if errors.Is(err, ErrHost) || seen.Fingerprint != "" && seen != target.Trusted {
			return seen, ErrHost
		}
		if seen.Fingerprint == "" {
			return seen, ErrNetwork
		}
		return seen, ErrAuth
	}
	defer client.Close()
	if seen != target.Trusted {
		return seen, ErrHost
	}
	err = do(client)
	if ctx.Err() != nil {
		return seen, ctx.Err()
	}
	return seen, err
}

func Probe(ctx context.Context, target Target, secret []byte) (Identity, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return Connect(ctx, target, secret, KeepAlive)
}
func KeepAlive(c *ssh.Client) error {
	// A negative reply also proves the authenticated transport responded.
	// Do not request a session, exec, subsystem, forwarding or PTY.
	_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
	if err != nil {
		return ErrNetwork
	}
	return nil
}
