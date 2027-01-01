package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/notifications/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	verification = "notifications.verify.request"
	removeEmail  = "notifications.email.remove"
	testEmail    = "notifications.test"
)

type profile struct {
	Actor                                access.Subject
	Revision, Until, Requested, Channel  int64
	Verified, Pending                    []byte
	Nonce                                string
	Attempts                             int
	Devices, Services, Mounts, Workflows bool
	Minimum                              string
}

func readProfile(ctx context.Context, tx *sql.Tx, space, member string) (profile, error) {
	var p profile
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT actor,revision,verified,pending,nonce,expires_at,attempts,requested_at,channel,devices,services,mounts,workflow_mail,minimum
 FROM notification_email WHERE space_id=? AND member_id=?`, space, member).Scan(&raw, &p.Revision, &p.Verified, &p.Pending, &p.Nonce,
		&p.Until, &p.Attempts, &p.Requested, &p.Channel, &p.Devices, &p.Services, &p.Mounts, &p.Workflows, &p.Minimum)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &p.Actor)
	}
	if err == nil && (p.Actor.Space != space || p.Actor.Member != member) {
		return profile{}, access.ErrDenied
	}
	return p, err
}
func personal(ctx context.Context, tx *sql.Tx, a access.Subject) (profile, error) {
	p, err := readProfile(ctx, tx, a.Space, a.Member)
	if err != nil {
		return profile{}, err
	}
	if p.Actor != a {
		return profile{Actor: a, Revision: p.Revision, Minimum: "normal"}, nil
	}
	return p, nil
}
func saveProfile(ctx context.Context, tx *sql.Tx, p profile) error {
	raw, err := json.Marshal(p.Actor)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO notification_email(space_id,member_id,actor,revision,verified,pending,nonce,expires_at,
 attempts,requested_at,channel,devices,services,mounts,workflow_mail,minimum) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,member_id) DO UPDATE SET actor=excluded.actor,revision=excluded.revision,verified=excluded.verified,
 pending=excluded.pending,nonce=excluded.nonce,expires_at=excluded.expires_at,attempts=excluded.attempts,
 requested_at=excluded.requested_at,channel=excluded.channel,devices=excluded.devices,services=excluded.services,mounts=excluded.mounts,workflow_mail=excluded.workflow_mail,minimum=excluded.minimum`,
		p.Actor.Space, p.Actor.Member, raw, p.Revision, p.Verified, p.Pending, p.Nonce, p.Until, p.Attempts, p.Requested, p.Channel, p.Devices, p.Services, p.Mounts, p.Workflows, p.Minimum)
	return err
}

func associated(a access.Subject) []byte {
	return []byte(fmt.Sprintf("%s/%s/%d", a.Space, a.Member, a.MemberRevision))
}
func (s *Service) address(p profile, pending bool) (string, error) {
	raw := p.Verified
	if pending {
		raw = p.Pending
	}
	if len(raw) == 0 {
		return "", access.ErrDenied
	}
	v, err := s.box.Open(nil, nil, raw, associated(p.Actor))
	defer clear(v)
	if err != nil || !transport.Address(string(v)) {
		return "", access.ErrDenied
	}
	return string(v), nil
}

func (s *Service) masked(p profile, pending bool) (string, error) {
	addr, err := s.address(p, pending)
	if err != nil {
		return "", err
	}
	_, host, _ := strings.Cut(addr, "@")
	return addr[:1] + "***@" + host, nil
}

// Codes are derived at dispatch and verification only. Neither the clear
// code nor a reusable password appears in a queue item or a log.
func (s *Service) code(p profile) string {
	mac := hmac.New(sha256.New, s.codeKey)
	mac.Write(associated(p.Actor))
	mac.Write([]byte(p.Nonce))
	mac.Write(p.Pending)
	return fmt.Sprintf("%08d", binary.BigEndian.Uint64(mac.Sum(nil))%100000000)
}

func (s *Service) Profile(ctx context.Context) (api.EmailProfile, error) {
	var out api.EmailProfile
	err := s.Run(ctx, "notifications.profile", receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := personal(ctx, tx, a)
		if err != nil {
			return err
		}
		c, err := s.liveChannel(ctx, tx, a.Space)
		if err != nil && !unavailable(err) {
			return err
		}
		out = api.EmailProfile{Ready: err == nil, Channel: c.Settings.Revision, Revision: p.Revision, Devices: p.Devices, Services: p.Services, Mounts: p.Mounts, Workflows: p.Workflows, Minimum: p.Minimum, Verified: len(p.Verified) > 0}
		if p.Until > s.Bus.Now().UnixMilli() && p.Attempts < 5 {
			out.PendingUntil = p.Until
			out.PendingMasked, err = s.masked(p, true)
			if err != nil {
				return err
			}
		}
		if out.Verified {
			out.Masked, err = s.masked(p, false)
			return err
		}
		return nil
	})
	if err != nil {
		return api.EmailProfile{}, err
	}
	return out, nil
}

type request struct {
	Actor                   access.Subject
	Address                 string
	Channel, Last, Revision int64
	Nonce                   string
}

func (s *Service) inspectRequest(ctx context.Context, tx *sql.Tx, a access.Subject, address string) (request, error) {
	if !transport.Address(address) {
		return request{}, access.ErrInvalid
	}
	c, err := s.liveChannel(ctx, tx, a.Space)
	if err != nil {
		return request{}, err
	}
	p, err := personal(ctx, tx, a)
	if err != nil {
		return request{}, err
	}
	now := s.Bus.Now()
	if p.Requested > now.Add(-time.Minute).UnixMilli() {
		return request{}, access.ErrLimit
	}
	var total, mine int
	if err = tx.QueryRowContext(ctx, `SELECT count(*),count(CASE WHEN member_id=? THEN 1 END) FROM notification_mail
 WHERE space_id=? AND kind='verify' AND created_at>?`, a.Member, a.Space, now.Add(-time.Hour).UnixMilli()).Scan(&total, &mine); err != nil {
		return request{}, err
	}
	if mine >= 5 || total >= 100 {
		return request{}, access.ErrLimit
	}
	return request{a, address, c.Settings.Revision, p.Requested, p.Revision, p.Nonce}, nil
}

func removal(p profile, revision int64) error {
	if p.Revision != revision || len(p.Verified) == 0 && len(p.Pending) == 0 {
		return access.ErrConflict
	}
	return nil
}

func (s *Service) ReviewEmail(ctx context.Context, in api.EmailReview) (api.Ticket, error) {
	// The original address-only request remains valid. A test and a removal
	// always use the caller's recorded profile, never a supplied recipient.
	switch {
	case in.Action == "" && in.Revision == 0:
		return s.Acknowledge(ctx, verification, receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
			return s.inspectRequest(ctx, tx, a, in.Address)
		})
	case in.Action == "test" && in.Address == "":
		return s.Acknowledge(ctx, testEmail, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
			return s.inspectTest(ctx, tx, a, in.Revision)
		})
	case in.Action == "remove" && in.Address == "":
		return s.Acknowledge(ctx, removeEmail, receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
			p, err := personal(ctx, tx, a)
			if err != nil {
				return nil, err
			}
			return p, removal(p, in.Revision)
		})
	default:
		return api.Ticket{}, access.ErrInvalid
	}
}
func (s *Service) RequestEmail(ctx context.Context, in api.EmailRequest) (api.EmailProfile, error) {
	err := s.Run(ctx, verification, receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		req, err := s.inspectRequest(ctx, tx, a, in.Address)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, verification, req); err != nil {
			return err
		}
		p, err := personal(ctx, tx, a)
		if err != nil {
			return err
		}
		now := s.Bus.Now()
		p.Nonce, p.Channel, p.Requested, p.Until, p.Attempts = rand.Text(), req.Channel, now.UnixMilli(), now.Add(10*time.Minute).UnixMilli(), 0
		p.Pending = s.box.Seal(nil, nil, []byte(in.Address), associated(a))
		if err = saveProfile(ctx, tx, p); err != nil {
			return err
		}
		_, err = s.enqueue(ctx, tx, p, req.Channel, "verify", p.Nonce, "")
		return err
	})
	if err != nil {
		return api.EmailProfile{}, err
	}
	return s.Profile(ctx)
}

func (s *Service) VerifyEmail(ctx context.Context, in api.EmailVerify) (api.EmailProfile, error) {
	const action = "notifications.verify.confirm"
	verified := false
	err := s.Run(ctx, action, receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := personal(ctx, tx, a)
		if err != nil {
			return err
		}
		if len(p.Pending) == 0 || p.Attempts >= 5 || p.Until <= s.Bus.Now().UnixMilli() {
			return access.ErrDenied
		}
		c, err := s.liveChannel(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		if c.Settings.Revision != p.Channel {
			return access.ErrConflict
		}
		// Regranting the receive permission must not revive a code that was
		// requested under a different authorization.
		var stamp string
		err = tx.QueryRowContext(ctx, `SELECT stamp FROM notification_mail WHERE space_id=? AND member_id=?
 AND kind='verify' AND source_id=? AND channel=?`, a.Space, a.Member, p.Nonce, p.Channel).Scan(&stamp)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrDenied
		}
		if err != nil {
			return err
		}
		live, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: receive})
		if err != nil {
			return err
		}
		if live != stamp {
			return access.ErrDenied
		}
		if subtle.ConstantTimeCompare([]byte(s.code(p)), []byte(in.Code)) != 1 {
			p.Attempts++
			if p.Attempts >= 5 {
				p.Pending, p.Nonce, p.Until = nil, "", 0
			}
			if err = saveProfile(ctx, tx, p); err != nil {
				return err
			}
			return s.Bus.Audit(ctx, tx, a.Trace(a.Member), action, "denied")
		}
		// A different destination always requires fresh opt-in.
		p.Verified, p.Pending, p.Nonce, p.Until = p.Pending, nil, "", 0
		p.Revision++
		p.Devices, p.Services, p.Mounts, p.Workflows, p.Minimum = false, false, false, false, "normal"
		if err = saveProfile(ctx, tx, p); err != nil {
			return err
		}
		verified = true
		return s.Audit(ctx, tx, a, action, a.Member)
	})
	if err != nil {
		return api.EmailProfile{}, err
	}
	if !verified {
		return api.EmailProfile{}, access.ErrDenied
	}
	return s.Profile(ctx)
}

func (s *Service) Preferences(ctx context.Context, in api.EmailPreferences) (api.EmailProfile, error) {
	const action = "notifications.preferences"
	err := s.Run(ctx, action, receive, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := personal(ctx, tx, a)
		if err != nil {
			return err
		}
		if p.Revision != in.Revision {
			return access.ErrConflict
		}
		if in.Remove {
			if in.Devices || in.Services || in.Mounts != nil && *in.Mounts || in.Workflows != nil && *in.Workflows || in.Minimum != "" {
				return access.ErrInvalid
			}
			if err = removal(p, in.Revision); err != nil {
				return err
			}
			if err = s.ConsumeImpact(ctx, tx, in.Token, removeEmail, p); err != nil {
				return err
			}
			p.Verified, p.Pending, p.Nonce, p.Until = nil, nil, "", 0
			p.Mounts, p.Workflows, p.Minimum = false, false, "normal"
		} else {
			if in.Token != "" || in.Minimum != "" && severity(in.Minimum) == 0 {
				return access.ErrInvalid
			}
			if len(p.Verified) == 0 {
				return access.ErrDenied
			}
			// Older callers update subscriptions only. Never widen the
			// recipient's saved threshold when the new field is absent.
			if in.Minimum != "" {
				p.Minimum = in.Minimum
			}
			if in.Devices && !p.Devices {
				if s.Device == nil {
					return access.ErrDenied
				}
				for _, point := range []string{"notices.read", "events.subscribe"} {
					if _, err = s.ScopeFilter(ctx, tx, point); err != nil {
						return err
					}
				}
			}
			if in.Services && !p.Services {
				if s.Monitoring == nil {
					return access.ErrDenied
				}
				if _, err = s.ScopeFilter(ctx, tx, "services.read"); err != nil {
					return err
				}
			}
			if in.Mounts != nil && *in.Mounts && !p.Mounts {
				if s.Mount == nil {
					return access.ErrDenied
				}
				if err = s.Bus.Require(ctx, tx, "ssh"); err != nil {
					return err
				}
				for _, point := range []string{"nodes.read", "ssh.read", "ssh.collect"} {
					if _, err = s.ScopeFilter(ctx, tx, point); err != nil {
						return err
					}
				}
			}
			if in.Workflows != nil && *in.Workflows && !p.Workflows {
				if s.WorkflowDelivery == nil {
					return access.ErrDenied
				}
				for _, name := range []string{"projects", "engine"} {
					if err = s.Bus.Require(ctx, tx, name); err != nil {
						return err
					}
					if _, err = s.ScopeFilter(ctx, tx, name+".read"); err != nil {
						return err
					}
				}
			}
			if in.Workflows != nil {
				p.Workflows = *in.Workflows
			}
			if in.Mounts != nil {
				p.Mounts = *in.Mounts
			}
		}
		p.Devices, p.Services = in.Devices, in.Services
		p.Revision++
		if err = saveProfile(ctx, tx, p); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, action, a.Member)
	})
	if err != nil {
		return api.EmailProfile{}, err
	}
	return s.Profile(ctx)
}
