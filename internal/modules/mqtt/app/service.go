// Package app owns the installation-wide MQTT bridge configuration.
package app

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/mqtt/bridge"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/mqtt5"
)

type Dependencies struct {
	Bridge   bridge.Bridge
	Preset   mqtt5.Config
	Root     func(context.Context, *sql.Tx, access.Subject) (bool, error)
	Affected func(context.Context, *sql.Tx) (int, error)
}

type trial struct {
	token   string
	action  string
	actor   access.Subject
	expires int64
	data    []byte
}

type Service struct {
	access.Runtime
	host mqtt5.Config
	box  cipher.AEAD
	deps Dependencies
	// Serialize probe / handover without holding a DB transaction across I/O.
	mu                sync.Mutex
	current, previous []byte
	revision          int64
	pending           trial
	lifetime          context.Context
	cancel            context.CancelFunc
	stopped           chan struct{}
	configured        atomic.Bool

	statsMu sync.RWMutex
	status  api.MQTTStatus
}

func New(ctx context.Context, r access.Runtime, key []byte, d Dependencies) (*Service, error) {
	box, err := newBox(key)
	if err != nil {
		return nil, err
	}
	s := &Service{Runtime: r, host: d.Preset, box: box, deps: d}
	if err := s.load(ctx); err != nil {
		return nil, err
	}
	if err := s.resetStatus(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) Configured() bool { return s.configured.Load() }

func (s *Service) resetStatus() error {
	v, err := s.unseal(s.current, s.revision, "current")
	if err != nil {
		return err
	}
	defer clear(v.Password)
	state := api.MQTTStatus{Revision: s.revision, Current: s.endpoint(v), Preset: s.host.URL != "", State: "disabled"}
	if len(s.previous) != 0 {
		p, err := s.unseal(s.previous, s.revision, "previous")
		if err != nil {
			return err
		}
		clear(p.Password)
		prev := s.endpoint(p)
		state.Previous = &prev
	}
	if v.Source == "host" && !state.Preset {
		state.State = "missing_preset"
	} else if v.Source != "disabled" {
		state.State = "connecting"
	}
	s.configured.Store(state.State == "connecting")
	s.statsMu.Lock()
	s.status = state
	s.statsMu.Unlock()
	return nil
}

func (s *Service) observe(event string) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	now := s.Bus.Now().UnixMilli()
	switch event {
	case "receive":
		s.status.ReceivedAt = now
	case "send":
		s.status.SentAt = now
	default:
		switch event {
		case "connected":
			s.status.ConnectedAt = now
		case "authentication", "certificate", "refused", "subscription", "unreachable", "reconnecting":
			s.status.Retries++
		}
		s.status.State = event
	}
}

func (s *Service) RunBridge(ctx context.Context) {
	s.mu.Lock()
	s.lifetime = ctx
	if s.Configured() {
		v, err := s.unseal(s.current, s.revision, "current")
		if err == nil {
			cfg, e := s.resolve(v)
			clear(v.Password)
			if e == nil {
				s.start(cfg, nil)
			} else {
				s.observe("invalid")
			}
		} else {
			s.observe("invalid")
		}
	}
	s.mu.Unlock()
	<-ctx.Done()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stop()
	clear(s.host.Password)
	s.pending = trial{}
}

func (s *Service) start(cfg mqtt5.Config, prepared *mqtt5.Session) {
	b := s.deps.Bridge
	b.Config = cfg
	b.Observe = s.observe
	lifetime, stop := context.WithCancel(s.lifetime)
	done := make(chan struct{})
	s.cancel, s.stopped = stop, done
	go func() { defer close(done); defer clear(cfg.Password); b.RunPrepared(lifetime, prepared) }()
}

func (s *Service) stop() {
	if s.cancel != nil {
		s.cancel()
		<-s.stopped
		s.cancel = nil
	}
}

func (s *Service) Status(ctx context.Context) (api.MQTTStatus, error) {
	var out api.MQTTStatus
	err := s.Run(ctx, "mqtt.status", "mqtt.read", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		s.statsMu.RLock()
		out = s.status
		s.statsMu.RUnlock()
		root, err := s.deps.Root(ctx, tx, a)
		if err != nil {
			return err
		}
		out.CanManage = root && s.Check(ctx, tx, "mqtt.manage") == nil
		if !out.CanManage {
			out.Current = api.MQTTEndpoint{Source: out.Current.Source}
			out.Previous = nil
			out.ReceivedAt, out.SentAt = 0, 0
			return nil
		}
		out.Affected, err = s.deps.Affected(ctx, tx)
		return err
	})
	if err != nil {
		return api.MQTTStatus{}, err
	}
	return out, nil
}

func (s *Service) authorize(ctx context.Context, fn access.Command) error {
	return s.Run(ctx, "mqtt.manage", "mqtt.manage", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		ok, err := s.deps.Root(ctx, tx, a)
		if err != nil {
			return err
		}
		if !ok {
			return access.ErrDenied
		}
		if err := s.Bus.Require(ctx, tx, "mqtt"); err != nil {
			return access.ErrDenied
		}
		return fn(ctx, tx, a)
	})
}

func (s *Service) Test(ctx context.Context, in api.MQTTChange) (api.MQTTStatus, error) {
	return s.change(ctx, in, false)
}
func (s *Service) Apply(ctx context.Context, in api.MQTTChange) (api.MQTTStatus, error) {
	return s.change(ctx, in, true)
}

func (s *Service) change(ctx context.Context, in api.MQTTChange, apply bool) (api.MQTTStatus, error) {
	var actor access.Subject
	var empty api.MQTTStatus
	if err := s.authorize(ctx, func(_ context.Context, _ *sql.Tx, a access.Subject) error { actor = a; return nil }); err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Revision != s.revision || s.lifetime == nil || s.lifetime.Err() != nil {
		return empty, access.ErrConflict
	}
	var v value
	var err error
	action := in.Action
	if apply {
		if in.Token == "" || in != (api.MQTTChange{Revision: in.Revision, Token: in.Token}) {
			return empty, access.ErrInvalid
		}
		if s.pending.actor != actor || s.pending.token != in.Token || s.pending.expires <= s.Bus.Now().UnixMilli() {
			return empty, access.ErrConflict
		}
		action = s.pending.action
		v, err = s.unseal(s.pending.data, s.revision, "trial")
		s.pending = trial{}
	} else {
		v, err = s.candidate(in)
	}
	if err != nil {
		return empty, err
	}
	defer clear(v.Password)
	cfg, err := s.resolve(v)
	if err != nil {
		return empty, err
	}
	var session *mqtt5.Session
	defer func() {
		if session != nil {
			session.Close()
		}
		clear(cfg.Password)
	}()
	result := "verified"
	if v.Source != "disabled" {
		probe, cancel := context.WithTimeout(ctx, 10*time.Second)
		session, result = bridge.Probe(probe, cfg)
		cancel()
	}
	var current, previous []byte
	var pending trial
	accepted := result == "verified"
	err = s.authorize(ctx, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != actor {
			return access.ErrDenied
		}
		if session != nil {
			select {
			case <-session.Done():
				accepted = false
				result = "unreachable"
			default:
			}
		}
		verb := "test"
		if apply {
			verb = "apply"
		}
		if accepted {
			if apply {
				current, previous, err = s.persist(ctx, tx, v)
				if err != nil {
					return err
				}
			} else {
				sealed, err := s.seal(v, s.revision, "trial")
				if err != nil {
					return err
				}
				pending = trial{token: rand.Text(), action: action, actor: actor, expires: s.Bus.Now().Add(2 * time.Minute).UnixMilli(), data: sealed}
			}
		}
		outcome := "failed"
		if accepted {
			outcome = "ok"
		}
		return s.Bus.Audit(ctx, tx, a.Trace("mqtt"), "mqtt."+verb+"."+action+"."+result, outcome)
	})
	if err != nil {
		return empty, err
	}
	if accepted && apply {
		s.stop()
		s.current, s.previous = current, previous
		s.revision++
		if err := s.resetStatus(); err != nil {
			return empty, errors.New("mqtt state unavailable")
		}
		if session != nil {
			s.start(cfg, session)
			cfg.Password = nil
			session = nil
		}
	} else if !apply {
		s.pending = pending
	}
	out, err := s.Status(ctx)
	if err != nil {
		return empty, err
	}
	if !out.CanManage {
		return empty, access.ErrDenied
	}
	out.Trial = result
	if !apply {
		ep := s.endpoint(v)
		out.Candidate = &ep
		out.Token, out.ExpiresAt = pending.token, pending.expires
	}
	return out, nil
}
