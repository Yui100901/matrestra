// Package bridge connects the host to an external MQTT 5 broker.
package bridge

import (
	"context"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
)

type Bridge struct {
	Config   mqtt5.Config
	Active   func(context.Context) bool
	Exchange func(context.Context, []byte, mqtt5.Route, string) (device.Response, error)
	Detach   func(context.Context) error
}

// Run owns exactly one clean broker session at a time. A failed subscription
// or broker outage cannot stop the management or native device listeners.
func (b *Bridge) Run(ctx context.Context) {
	delay := time.Second
	for ctx.Err() == nil {
		if b.Active(ctx) {
			if b.serve(ctx) {
				delay = time.Second
			} else {
				delay = min(delay*2, 10*time.Second)
			}
		} else {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (b *Bridge) serve(ctx context.Context) bool {
	s, err := mqtt5.Open(ctx, b.Config)
	if err != nil {
		return false
	}
	defer s.Close()
	if s.Subscribe(ctx, mqtt5.Requests()...) != nil {
		return false
	}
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
			return true
		case <-s.Done():
			return true
		case <-check.C:
			if !b.Active(ctx) {
				return true
			}
		case f := <-s.Frames():
			if ctx.Err() != nil {
				return true
			}
			select {
			case <-s.Done():
				return true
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
	res, err := b.Exchange(ctx, f.Payload, r, s.ID()+"."+r.Link)
	if err != nil {
		res = device.Reply(time.Now(), device.Request{}, device.Unavailable)
	}
	payload := device.EncodeReply(res)
	defer clear(payload)
	// Publish only to the deterministic reply topic. Never follow response
	// topics from the peer or re-issue a command if the reply cannot be sent.
	_ = s.Publish(ctx, mqtt5.Frame{Topic: r.Reply(), Payload: payload})
}
