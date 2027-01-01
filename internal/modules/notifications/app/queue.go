package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/store"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type item struct {
	api.MailItem
	Space, Member, Source, Target, Stamp string
	Channel, Revision                    int64
}

func readItem(ctx context.Context, tx *sql.Tx, space, id string) (item, error) {
	var v item
	err := tx.QueryRowContext(ctx, `SELECT id,space_id,member_id,kind,source_id,target,stamp,channel,revision,state,reason,attempts,updated_at,next_at
 FROM notification_mail WHERE space_id=? AND id=?`, space, id).Scan(&v.ID, &v.Space, &v.Member, &v.Kind, &v.Source, &v.Target, &v.Stamp, &v.Channel, &v.Revision, &v.State, &v.Reason, &v.Attempts, &v.At, &v.NextAt)
	if errors.Is(err, sql.ErrNoRows) {
		return item{}, access.ErrDenied
	}
	return v, err
}

func (s *Service) authorize(ctx context.Context, tx *sql.Tx, p profile, v item) (string, error) {
	if p.Revision != v.Revision || p.Actor.Space != v.Space || p.Actor.Member != v.Member {
		return "", access.ErrDenied
	}
	point := receive
	var check Source
	switch v.Kind {
	case "verify":
		if p.Nonce != v.Source || p.Channel != v.Channel || p.Attempts >= 5 || p.Until <= s.Bus.Now().UnixMilli() || len(p.Pending) == 0 {
			return "", access.ErrDenied
		}
	case "test":
		point = manage
	case "device":
		if !p.Devices || s.Device == nil {
			return "", access.ErrDenied
		}
		check = s.Device
	case "service":
		if !p.Services || s.Monitoring == nil {
			return "", access.ErrDenied
		}
		check = s.Monitoring
	case "mount":
		if !p.Mounts || s.Mount == nil {
			return "", access.ErrDenied
		}
		check = s.Mount
	case "workflow":
		if !p.Workflows || s.WorkflowDelivery == nil {
			return "", access.ErrDenied
		}
		check = s.workflowStamp
	default:
		return "", access.ErrInvalid
	}
	if v.Kind != "verify" && len(p.Verified) == 0 {
		return "", access.ErrDenied
	}
	if err := s.BackgroundSpace(ctx, tx, p.Actor, point); err != nil {
		return "", err
	}
	stamp, err := s.GrantStamp(ctx, tx, p.Actor, access.ObjectCheck{Point: point})
	if err != nil {
		return "", err
	}
	if check != nil {
		source, err := check(ctx, tx, p.Actor, v.Target, v.Source)
		if err != nil {
			return "", err
		}
		if source == "" {
			return "", access.ErrDenied
		}
		stamp += "." + source
	}
	return stamp, nil
}

// A manual retry must satisfy the same original address, subscriptions and
// grant checks as the worker. It cannot be redirected to a newer profile.
func (s *Service) recipient(ctx context.Context, tx *sql.Tx, v item) (profile, error) {
	p, err := readProfile(ctx, tx, v.Space, v.Member)
	if err != nil {
		return profile{}, err
	}
	stamp, err := s.authorize(ctx, tx, p, v)
	if err != nil {
		return profile{}, err
	}
	if stamp != v.Stamp {
		return profile{}, access.ErrDenied
	}
	return p, nil
}

func (s *Service) enqueue(ctx context.Context, tx *sql.Tx, p profile, channel int64, kind, source, target string, openings ...string) (api.MailItem, error) {
	now := s.Bus.Now().UnixMilli()
	v := item{MailItem: api.MailItem{ID: rand.Text(), Kind: kind, State: "queued", At: now, NextAt: now},
		Space: p.Actor.Space, Member: p.Actor.Member, Channel: channel, Revision: p.Revision, Source: source, Target: target}
	stamp, err := s.authorize(ctx, tx, p, v)
	if err != nil {
		return api.MailItem{}, err
	}
	// A recovery may only reach the same recipient, subscription, channel
	// and grant that admitted at least one corresponding opening.
	if len(openings) != 0 {
		var admitted bool
		for _, opening := range openings {
			err = store.Repeated(tx).QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM notification_mail
 WHERE space_id=? AND member_id=? AND kind=? AND source_id=? AND target=? AND revision=? AND channel=?
 AND stamp=? AND state NOT IN ('cancelled','failed','abandoned'))`,
				v.Space, v.Member, kind, opening, target, v.Revision, channel, stamp).Scan(&admitted)
			if err != nil {
				return api.MailItem{}, err
			}
			if admitted {
				break
			}
		}
		if !admitted {
			return api.MailItem{}, access.ErrDenied
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO notification_mail(id,space_id,member_id,kind,source_id,target,stamp,channel,revision,created_at,updated_at,state,next_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,'queued',?) ON CONFLICT(space_id,member_id,kind,source_id) DO NOTHING`,
		v.ID, v.Space, v.Member, v.Kind, source, target, stamp, channel, v.Revision, now, now, now)
	if err != nil {
		return api.MailItem{}, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return api.MailItem{}, err
	}
	return v.MailItem, s.Audit(ctx, tx, p.Actor, "notifications.queue."+kind, v.ID)
}

type testMessage struct {
	Recipient profile
	Channel   int64
}

func (s *Service) inspectTest(ctx context.Context, tx *sql.Tx, a access.Subject, revision int64) (testMessage, error) {
	c, err := s.liveChannel(ctx, tx, a.Space)
	if err != nil {
		return testMessage{}, err
	}
	p, err := personal(ctx, tx, a)
	if err != nil {
		return testMessage{}, err
	}
	if p.Revision != revision {
		return testMessage{}, access.ErrConflict
	}
	if _, err = s.address(p, false); err != nil {
		return testMessage{}, err
	}
	var recent bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notification_mail WHERE space_id=? AND member_id=? AND kind='test' AND created_at>?)`,
		a.Space, a.Member, s.Bus.Now().Add(-time.Minute).UnixMilli()).Scan(&recent); err != nil {
		return testMessage{}, err
	}
	if recent {
		return testMessage{}, access.ErrLimit
	}
	return testMessage{Recipient: p, Channel: c.Settings.Revision}, nil
}

func (s *Service) Test(ctx context.Context, in api.SMTPTest) (api.MailItem, error) {
	var out api.MailItem
	err := s.Run(ctx, testEmail, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		msg, err := s.inspectTest(ctx, tx, a, in.Revision)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, testEmail, msg); err != nil {
			return err
		}
		out, err = s.enqueue(ctx, tx, msg.Recipient, msg.Channel, "test", rand.Text(), "")
		return err
	})
	if err != nil {
		return api.MailItem{}, err
	}
	return out, nil
}

// A preference change advances the recipient revision. Pending deliveries
// and manual retries check that revision again in authorize.
func (p profile) accepts(level string) bool {
	minimum := severity(p.Minimum)
	return minimum > 0 && severity(level) >= minimum
}

func deviceLevel(kind string) string {
	switch kind {
	case "sustained":
		return "warning"
	case "recovery":
		return "normal"
	}
	return ""
}

func serviceLevel(e api.ServiceEvent) string {
	switch e.Kind {
	case "recovered", "retired":
		return "normal"
	case "open":
		if e.Cause == "latency" || e.Cause == "certificate_expiring" {
			return "warning"
		}
		return "failure"
	}
	return ""
}

// DeviceAlert is called only after the authorized local notice is recorded.
// Persisting an intent is the only side effect in the source transaction.
func (s *Service) DeviceAlert(ctx context.Context, tx *sql.Tx, a access.Subject, node, event, kind string) error {
	if err := s.Bus.Require(ctx, tx, moduleID); err != nil {
		return err
	}
	p, err := personal(ctx, tx, a)
	if err != nil || !p.Devices || !p.accepts(deviceLevel(kind)) {
		return err
	}
	c, err := readChannel(ctx, tx, a.Space)
	if err != nil || !c.Settings.Enabled {
		return err
	}
	_, err = s.enqueue(ctx, tx, p, c.Settings.Revision, "device", event, node)
	if unavailable(err) {
		return nil
	}
	return err
}

// ServiceAlert receives only incident transitions selected by the monitor,
// including its own maintenance-window suppression and recovery rules.
func (s *Service) ServiceAlert(ctx context.Context, tx *sql.Tx, space, target string, e api.ServiceEvent) error {
	if e.Muted || e.IncidentID == "" {
		return nil
	}
	level := serviceLevel(e)
	var openings []string
	if level == "normal" {
		openings = []string{e.IncidentID + ".open"}
	}
	return s.alert(ctx, tx, space, target, "service", e.IncidentID+"."+e.Kind, level, openings)
}

// MountAlert receives only opaque transition IDs from the metrics owner.
// A sample may close several independent groups of previous openings.
func (s *Service) MountAlert(ctx context.Context, tx *sql.Tx, space, node, event string, previous []string) error {
	if len(previous) == 0 {
		return s.alert(ctx, tx, space, node, "mount", event+".high", "warning", nil)
	}
	openings := make([]string, len(previous))
	for i, id := range previous {
		openings[i] = id + ".high"
	}
	return s.alert(ctx, tx, space, node, "mount", event+".recovered", "normal", openings)
}

func (s *Service) alert(ctx context.Context, tx *sql.Tx, space, target, kind, source, level string, openings []string) error {
	if err := s.Bus.Require(ctx, tx, moduleID); err != nil {
		return err
	}
	c, err := readChannel(ctx, tx, space)
	if err != nil {
		return err
	}
	if !c.Settings.Enabled {
		return work.ErrUnavailable
	}
	rows, err := tx.QueryContext(ctx, `SELECT member_id FROM notification_email
 WHERE space_id=? AND verified IS NOT NULL AND
 ((?='service' AND services=1) OR (?='mount' AND mounts=1) OR (?='workflow' AND workflow_mail=1))`,
		space, kind, kind, kind)
	if err != nil {
		return err
	}
	defer rows.Close()
	accepted := false
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		p, err := readProfile(ctx, tx, space, id)
		if err != nil {
			return err
		}
		if !p.accepts(level) {
			continue
		}
		_, err = s.enqueue(ctx, tx, p, c.Settings.Revision, kind, source, target, openings...)
		if err == nil {
			accepted = true
		} else if !unavailable(err) {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// A nil return marks the incident as notified and enables a closing
	// message. Keep unaddressed incidents local, including after a re-grant.
	if !accepted {
		return work.ErrUnavailable
	}
	return nil
}
