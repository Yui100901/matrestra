package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const DeviceTLSKeyPurpose = "identity/device-tls/v1"

// Reserve has no application-level side effects until the returned closure
// commits. The caller must either publish the socket or release it.
type TLSWiring struct {
	Root               func(context.Context, *sql.Tx, access.Subject) (bool, error)
	Reserve            func(string, *tls.Certificate) (func(bool), bool)
	Running            func() bool
	HostListen         string
	HostPair           *tls.Certificate
	HTTPSPath, WSSPath string
}

type TLSController struct {
	access.Runtime
	TLSWiring
	box               cipher.AEAD
	mu                sync.Mutex
	current, previous []byte
	status            api.DeviceTLSStatus
	trial             tlsTrial
}
type tlsCredential struct {
	Source, Listen, ServerName, KeyRef string
	Certificate, PrivateKey            []byte
}
type tlsTrial struct {
	token, action string
	actor         access.Subject
	expires       int64
	sealed        []byte
}

func (s *TLSController) seal(v tlsCredential, rev int64, slot string) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return s.box.Seal(nil, nil, plain, []byte(fmt.Sprintf("%s/%d/%s", DeviceTLSKeyPurpose, rev, slot))), nil
}
func (s *TLSController) open(body []byte, slot string) (tlsCredential, error) {
	var v tlsCredential
	plain, err := s.box.Open(nil, nil, body, []byte(fmt.Sprintf("%s/%d/%s", DeviceTLSKeyPurpose, s.status.Revision, slot)))
	if err != nil {
		return v, err
	}
	defer clear(plain)
	err = json.Unmarshal(plain, &v)
	return v, err
}

func NewDeviceTLS(ctx context.Context, rt access.Runtime, w TLSWiring, key []byte) (*TLSController, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	s := &TLSController{Runtime: rt, TLSWiring: w, box: box}
	s.status.HTTPSPath, s.status.WSSPath = w.HTTPSPath, w.WSSPath
	s.status.Preset = w.HostPair != nil
	err = s.Bus.DB.Read().QueryRowContext(ctx, "SELECT revision,current_value,previous_value FROM device_tls_settings WHERE singleton=1").Scan(&s.status.Revision, &s.current, &s.previous)
	if errors.Is(err, sql.ErrNoRows) {
		source := "disabled"
		if w.HostListen != "" {
			source = "host"
		}
		s.current, err = s.seal(tlsCredential{Source: source}, 0, "current")
	}
	if err != nil {
		return nil, err
	}
	if len(s.previous) > 0 {
		v, err := s.open(s.previous, "previous")
		if err != nil {
			return nil, err
		}
		ep, _, _ := s.pair(v)
		clear(v.PrivateKey)
		s.status.Previous = &ep
	}
	v, err := s.open(s.current, "current")
	if err != nil {
		return nil, err
	}
	defer clear(v.PrivateKey)
	ep, pair, state := s.pair(v)
	s.status.Current = ep
	if state == "verified" {
		finish, ok := s.Reserve(ep.Listen, pair)
		if ok {
			finish(true)
			state = listenerState(ep)
		} else {
			state = "occupied"
		}
	}
	// A stale address or expired credential must be repairable from the console.
	s.status.State = state
	return s, nil
}

func listenerState(ep api.DeviceTLSEndpoint) string {
	if ep.Source == "disabled" {
		return "disabled"
	}
	return "listening"
}

func (s *TLSController) authorize(ctx context.Context, fn access.Command) error {
	return s.Run(ctx, "identity.listener", "identity.listener", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		root, err := s.Root(ctx, tx, a)
		if err != nil {
			return err
		}
		if !root || s.Bus.Require(ctx, tx, "identity") != nil {
			return access.ErrDenied
		}
		return fn(ctx, tx, a)
	})
}

func (s *TLSController) summary(count int) api.DeviceTLSStatus {
	out := s.status
	out.Affected = count
	if out.State == "listening" {
		if !s.Running() {
			out.State = "interrupted"
		} else if time.Now().UnixMilli() >= out.Current.NotAfter {
			out.State = "expired"
		}
	}
	return out
}
func (s *TLSController) actor(ctx context.Context) (access.Subject, int, error) {
	var actor access.Subject
	var count int
	err := s.authorize(ctx, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		actor = a
		return tx.QueryRowContext(ctx, "SELECT count(*) FROM device_sessions WHERE channel IN ('https','wss') AND ended_at IS NULL AND detached_at=0 AND idle_until>?", s.Bus.Now().UnixMilli()).Scan(&count)
	})
	return actor, count, err
}
func (s *TLSController) Status(ctx context.Context) (api.DeviceTLSStatus, error) {
	_, count, err := s.actor(ctx)
	if err != nil {
		return api.DeviceTLSStatus{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.summary(count), nil
}

func (s *TLSController) candidate(in api.DeviceTLSChange) (tlsCredential, error) {
	if in.Token != "" || in.Action != "replace" && in.Action != "move" && in != (api.DeviceTLSChange{Action: in.Action, Revision: in.Revision}) {
		return tlsCredential{}, access.ErrInvalid
	}
	switch in.Action {
	case "replace", "move":
		addr, err := netip.ParseAddrPort(in.Listen)
		if err != nil || addr.Port() == 0 || addr.Addr().Zone() != "" || addr.Addr().IsMulticast() || len(in.ServerName) > 253 {
			return tlsCredential{}, access.ErrInvalid
		}
		if in.Action == "move" {
			if in.PrivateKey != "" || in.Certificate != "" {
				return tlsCredential{}, access.ErrInvalid
			}
			v, err := s.open(s.current, "current")
			if err != nil {
				return v, err
			}
			if v.Source != "console" {
				clear(v.PrivateKey)
				return tlsCredential{}, access.ErrInvalid
			}
			v.Listen, v.ServerName = addr.String(), in.ServerName
			return v, nil
		}
		if len(in.Certificate) > 256<<10 || len(in.PrivateKey) > 64<<10 || in.PrivateKey == "" || in.Certificate == "" {
			return tlsCredential{}, access.ErrInvalid
		}
		return tlsCredential{Source: "console", Listen: addr.String(), ServerName: in.ServerName, KeyRef: rand.Text(), Certificate: []byte(in.Certificate), PrivateKey: []byte(in.PrivateKey)}, nil
	case "disable":
		return tlsCredential{Source: "disabled"}, nil
	case "preset":
		return tlsCredential{Source: "host"}, nil
	case "rollback":
		if len(s.previous) == 0 {
			return tlsCredential{}, access.ErrConflict
		}
		return s.open(s.previous, "previous")
	}
	return tlsCredential{}, access.ErrInvalid
}
func (s *TLSController) Test(ctx context.Context, in api.DeviceTLSChange) (api.DeviceTLSStatus, error) {
	return s.change(ctx, in, false)
}
func (s *TLSController) Apply(ctx context.Context, in api.DeviceTLSChange) (api.DeviceTLSStatus, error) {
	return s.change(ctx, in, true)
}

func (s *TLSController) change(ctx context.Context, in api.DeviceTLSChange, apply bool) (api.DeviceTLSStatus, error) {
	var empty api.DeviceTLSStatus
	actor, count, err := s.actor(ctx)
	if err != nil {
		return empty, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Revision != s.status.Revision {
		return empty, access.ErrConflict
	}
	var v tlsCredential
	action := in.Action
	if apply {
		trial := s.trial
		if in.Token == "" || in != (api.DeviceTLSChange{Revision: in.Revision, Token: in.Token}) {
			return empty, access.ErrInvalid
		}
		if trial.actor != actor || trial.token != in.Token || trial.expires <= s.Bus.Now().UnixMilli() {
			return empty, access.ErrConflict
		}
		v, err = s.open(trial.sealed, "trial")
		action = trial.action
	} else {
		v, err = s.candidate(in)
	}
	s.trial = tlsTrial{}
	if err != nil {
		return empty, err
	}
	defer clear(v.PrivateKey)
	ep, pair, state := s.pair(v)
	var finish func(bool)
	publish := false
	if state == "verified" {
		var ok bool
		finish, ok = s.Reserve(ep.Listen, pair)
		if !ok {
			state = "occupied"
		} else {
			defer func() {
				if !publish {
					finish(false)
				}
			}()
		}
	}
	var next, prior []byte
	var pending tlsTrial
	err = s.authorize(ctx, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != actor {
			return access.ErrDenied
		}
		op, result := "test", "failed"
		if apply {
			op = "apply"
		}
		if state == "verified" {
			result = "ok"
			if apply {
				next, prior, err = s.persist(ctx, tx, v)
				if err != nil {
					return err
				}
			} else {
				sealed, err := s.seal(v, in.Revision, "trial")
				if err != nil {
					return err
				}
				pending = tlsTrial{token: rand.Text(), action: action, actor: a, expires: s.Bus.Now().Add(2 * time.Minute).UnixMilli(), sealed: sealed}
			}
		}
		return s.Bus.Audit(ctx, tx, a.Trace("device-tls"), "identity.tls."+op+"."+action+"."+state, result)
	})
	if err != nil {
		return empty, err
	}
	if apply && state == "verified" {
		publish = true
		finish(true)
		s.current, s.previous = next, prior
		old := s.status.Current
		s.status.Previous = &old
		s.status.Current = ep
		s.status.State = listenerState(ep)
		s.status.Revision++
	} else {
		s.trial = pending
	}
	out := s.summary(count)
	out.Trial = state
	if !apply {
		out.Candidate = &ep
		out.Token, out.ExpiresAt = pending.token, pending.expires
	}
	return out, nil
}

func (s *TLSController) persist(ctx context.Context, tx *sql.Tx, v tlsCredential) ([]byte, []byte, error) {
	old, err := s.open(s.current, "current")
	if err != nil {
		return nil, nil, err
	}
	defer clear(old.PrivateKey)
	rev := s.status.Revision + 1
	next, err := s.seal(v, rev, "current")
	if err != nil {
		return nil, nil, err
	}
	prior, err := s.seal(old, rev, "previous")
	if err != nil {
		return nil, nil, err
	}
	var r sql.Result
	if rev == 1 {
		r, err = tx.ExecContext(ctx, "INSERT INTO device_tls_settings(singleton,revision,current_value,previous_value) VALUES(1,?,?,?) ON CONFLICT DO NOTHING", rev, next, prior)
	} else {
		r, err = tx.ExecContext(ctx, "UPDATE device_tls_settings SET revision=?,current_value=?,previous_value=? WHERE singleton=1 AND revision=?", rev, next, prior, rev-1)
	}
	if err != nil {
		return nil, nil, err
	}
	if n, e := r.RowsAffected(); e != nil {
		return nil, nil, e
	} else if n != 1 {
		return nil, nil, access.ErrConflict
	}
	return next, prior, nil
}
