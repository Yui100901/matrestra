package terminal

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

// A window exists only in this process, for one exact binding and release.
// Keep elapsed time as well as the absolute server cutoff. A slow response,
// a skewed wall clock or a delayed timer cannot extend the grant.
type graceWindow struct {
	binding  device.Binding
	features []device.Feature
	start    time.Time
	duration time.Duration
	until    int64
}

func (c *Client) forget() {
	c.windows = nil
	c.offline = false
}

func (c *Client) observe(now time.Time) int64 {
	n := now.UnixMilli()
	if n < c.lastClock {
		c.forget()
	}
	c.lastClock = n
	return n
}

// SetOfflineGrace opts into restricted local operation. Changing the setting
// invalidates previous grants. New clients always start with it disabled.
func (c *Client) SetOfflineGrace(enabled bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.grace != enabled {
		c.grace = enabled
		c.forget()
	}
}

var featureKey = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)

func validLease(l device.Lease, b device.Binding, sent, received int64, grace bool) bool {
	if b.InstallationID == "" || b.ReleaseID == "" || b.BindingID == "" || b.BindingGeneration <= 0 ||
		l.Binding != b || sent > received || l.StartedAt <= 0 || l.StartedAt > l.RefreshedAt ||
		l.RefreshedAt < sent-device.FutureSkew.Milliseconds() || l.RefreshedAt > received+device.Lifetime.Milliseconds() ||
		l.ExpiresAt <= max(received, l.RefreshedAt) || l.ExpiresAt > l.LicenseUntil ||
		l.ExpiresAt-l.RefreshedAt > device.SeatLifetime.Milliseconds() || l.Local == nil {
		return false
	}
	if l.GraceUntil == 0 {
		return len(l.Local) == 0
	}
	if !grace || l.GraceUntil <= l.RefreshedAt || l.GraceUntil > l.ExpiresAt || len(l.Local) == 0 || len(l.Local) > 128 {
		return false
	}
	seen := make(map[string]bool, len(l.Local))
	for _, f := range l.Local {
		if !featureKey.MatchString(f.Key) || seen[f.Key] || f.Capability <= 0 || f.Capability > 2147483647 {
			return false
		}
		seen[f.Key] = true
	}
	return true
}

// Heartbeat requests or refreshes one seat. A transport failure never reports
// success. Call OfflineAllowed separately for a local-only fallback.
func (c *Client) Heartbeat(ctx context.Context, b device.Binding) (device.Lease, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	start := c.now()
	c.observe(start)
	if w, ok := c.windows[b.InstallationID]; ok && w.binding != b {
		delete(c.windows, b.InstallationID)
	}
	var l device.Lease
	err := c.invokeLocked(ctx, "heartbeat", device.Heartbeat{Binding: b, Grace: c.grace}, &l)
	if err != nil {
		return device.Lease{}, err
	}
	received := c.observe(c.now())
	if !validLease(l, b, start.UnixMilli(), received, c.grace) {
		c.forget()
		return device.Lease{}, device.ErrInvalid
	}
	delete(c.windows, b.InstallationID)
	end := min(l.GraceUntil, l.ExpiresAt, l.LicenseUntil, c.idleUntil)
	if end > max(received, l.RefreshedAt) {
		if c.windows == nil {
			c.windows = make(map[string]graceWindow)
		}
		elapsed := time.Duration(end-l.RefreshedAt) * time.Millisecond
		c.windows[b.InstallationID] = graceWindow{
			binding: b, features: slices.Clone(l.Local), start: start,
			duration: elapsed, until: min(end, start.Add(elapsed).UnixMilli()),
		}
	}
	return l, nil
}

// OfflineAllowed requires an actual loss of contact and a recent positive
// heartbeat. It cannot authorize a remote action, renew a seat or grant
// features missing from the server's local-only projection.
func (c *Client) OfflineAllowed(b device.Binding, f device.Feature) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	n := c.observe(now)
	w, ok := c.windows[b.InstallationID]
	if !ok || !c.grace || c.session == "" || b != w.binding {
		return false
	}
	if n >= min(c.idleUntil, w.until) || now.Before(w.start) || now.Sub(w.start) >= w.duration {
		delete(c.windows, b.InstallationID)
		return false
	}
	return c.offline && slices.Contains(w.features, f)
}

// Authorize always performs a fresh online check, including during an outage.
func (c *Client) Authorize(ctx context.Context, b device.Binding, f device.Feature) error {
	return c.invoke(ctx, "authorize", device.Authorization{Binding: b, Feature: f}, &struct{}{})
}

// RunHeartbeat sends the first request immediately and then every minute.
// It retries contact failures only. On cancellation or explicit rejection the
// caller decides when to authenticate or request a seat again.
func (c *Client) RunHeartbeat(ctx context.Context, b device.Binding) error {
	ticker := time.NewTicker(device.HeartbeatInterval)
	defer ticker.Stop()
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if w, ok := c.windows[b.InstallationID]; ok && w.binding == b {
			delete(c.windows, b.InstallationID)
		}
	}()
	for {
		_, err := c.Heartbeat(ctx, b)
		if err != nil && !errors.Is(err, ErrTransport) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
