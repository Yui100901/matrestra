// Package bridge connects the host to an external MQTT 5 broker.
package bridge

import (
	"context"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
)

type Bridge struct {
	Config   mqtt5.Config
	Observe  func(string)
	Active   func(context.Context) bool
	Exchange func(context.Context, []byte, mqtt5.Route, string) (device.Response, error)
	Detach   func(context.Context) error
}

// Run owns exactly one clean broker session at a time. A failed subscription
// or broker outage cannot stop the management or native device listeners.
func (b *Bridge) Run(ctx context.Context) { b.RunPrepared(ctx, nil) }

func (b *Bridge) report(v string) {
	if b.Observe != nil {
		b.Observe(v)
	}
}

func failure(err error) string {
	switch {
	case errors.Is(err, mqtt5.ErrCertificate):
		return "certificate"
	case errors.Is(err, mqtt5.ErrAuthentication):
		return "authentication"
	case errors.Is(err, mqtt5.ErrRefused):
		return "refused"
	default:
		return "unreachable"
	}
}

func Probe(ctx context.Context, cfg mqtt5.Config) (*mqtt5.Session, string) {
	return connect(ctx, cfg, mqtt5.OpenPaused)
}

func connect(ctx context.Context, cfg mqtt5.Config, open func(context.Context, mqtt5.Config) (*mqtt5.Session, error)) (*mqtt5.Session, string) {
	session, err := open(ctx, cfg)
	if err != nil {
		return nil, failure(err)
	}
	if err := session.Subscribe(ctx, mqtt5.Requests()...); err != nil {
		session.Close()
		return nil, "subscription"
	}
	return session, "verified"
}

// RunPrepared takes ownership of an already subscribed but muted candidate
// only once the previous bridge has drained and detached its device sessions.
func (b *Bridge) RunPrepared(ctx context.Context, first *mqtt5.Session) {
	defer func() {
		if first != nil {
			first.Close()
		}
	}()
	delay := time.Second
	for ctx.Err() == nil {
		if b.Active(ctx) {
			session := first
			first = nil
			if session == nil {
				b.report("connecting")
				var state string
				session, state = connect(ctx, b.Config, mqtt5.Open)
				if session == nil {
					b.report(state)
				}
			}
			if session != nil {
				b.serve(ctx, session)
				b.report("reconnecting")
				delay = time.Second
			} else {
				delay = min(delay*2, 10*time.Second)
			}
		} else {
			if first != nil {
				first.Close()
				first = nil
			}
			b.report("paused")
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (b *Bridge) serve(ctx context.Context, s *mqtt5.Session) {
	defer s.Close()
	if ctx.Err() != nil || !b.Active(ctx) {
		return
	}
	s.Activate()
	b.report("connected")
	// On loss mark only the bridge's channel unreachable. Generation and lease
	// checks remain the authority, including after a failed cleanup write.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), device.RequestTimeout)
		defer cancel()
		_ = b.Detach(cleanup)
	}()
	check := time.NewTicker(time.Second)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.Done():
			return
		case <-check.C:
			if !b.Active(ctx) {
				return
			}
		case f := <-s.Frames():
			if ctx.Err() != nil {
				return
			}
			select {
			case <-s.Done():
				return
			default:
			}
			b.handle(ctx, s, f)
		}
	}
}

func (b *Bridge) handle(ctx context.Context, s *mqtt5.Session, f mqtt5.Frame) {
	defer clear(f.Payload)
	r, ok := mqtt5.Parse(f.Topic)
	if !ok || r.Request() != f.Topic || !r.Matches(f.Payload) {
		return
	}
	ctx, stop := context.WithTimeout(ctx, device.RequestTimeout)
	defer stop()
	b.report("receive")
	res, err := b.Exchange(ctx, f.Payload, r, s.ID()+"."+r.Link)
	if err != nil {
		res = device.Reply(time.Now(), device.Request{}, device.Unavailable)
	}
	payload := device.EncodeReply(res)
	defer clear(payload)
	// Publish only to the deterministic reply topic. Never follow response
	// topics from the peer or re-issue a command if the reply cannot be sent.
	if err := s.Publish(ctx, mqtt5.Frame{Topic: r.Reply(), Payload: payload}); err == nil {
		b.report("send")
	}
}
