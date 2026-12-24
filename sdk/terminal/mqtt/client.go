// Package mqtt supplies a single MQTT 5 transport for terminal.Client.
package mqtt

import (
	"context"
	"errors"
	"sync"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type Conn struct {
	mu      sync.Mutex
	session *mqtt5.Session
	topics  map[string]bool
}

func Dial(ctx context.Context, cfg mqtt5.Config) (*Conn, error) {
	s, err := mqtt5.Open(ctx, cfg)
	if err != nil {
		return nil, convert(err)
	}
	return &Conn{session: s, topics: make(map[string]bool)}, nil
}

// ClientID identifies this clean broker connection for topic ACLs.
func (c *Conn) ClientID() string { return c.session.ID() }
func (c *Conn) Close() error     { return c.session.Close() }
func convert(err error) error {
	if errors.Is(err, mqtt5.ErrClosed) {
		return terminal.ErrTransport
	}
	return err
}

func (c *Conn) Exchange(ctx context.Context, packet []byte) (device.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero device.Response
	q, ok := terminal.Outbound(ctx)
	env, err := device.Parse(packet)
	if !ok || err != nil {
		return zero, device.ErrInvalid
	}
	kind, id := env.Lookup()
	r := mqtt5.Route{Key: kind + "." + id, Link: c.session.ID(), Lane: mqtt5.Lane(q)}
	if !r.Valid() {
		return zero, device.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, device.RequestTimeout)
	defer cancel()
	if !c.topics[r.Reply()] {
		if len(c.topics) >= 5 {
			return zero, device.ErrInvalid
		}
		if err := c.session.Subscribe(ctx, r.Reply()); err != nil {
			return zero, convert(err)
		}
		c.topics[r.Reply()] = true
	}
	if err := c.session.Publish(ctx, mqtt5.Frame{Topic: r.Request(), Payload: packet}); err != nil {
		return zero, convert(err)
	}
	// PUBACK confirms broker delivery only. Wait for a non-retained business
	// response from the same route with the authenticated request ID.
	for {
		select {
		case <-ctx.Done():
			return zero, ctx.Err()
		case <-c.session.Done():
			return zero, terminal.ErrTransport
		case frame := <-c.session.Frames():
			if frame.Topic != r.Reply() {
				continue
			}
			var out device.Response
			if len(frame.Payload) > device.Limit(q.Operation) || device.Decode(frame.Payload, &out) != nil || !out.Valid() {
				return zero, device.ErrInvalid
			}
			if out.Correlation != "" && out.Correlation != q.ID {
				continue
			}
			if out.Code == device.OK && out.Correlation != q.ID {
				return zero, device.ErrInvalid
			}
			return out, nil
		}
	}
}
