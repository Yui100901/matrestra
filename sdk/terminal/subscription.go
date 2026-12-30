package terminal

import (
	"context"

	"github.com/Yui100901/matrestra/protocol/device"
)

// Subscription reads the currently bound plan using the authenticated
// installation, without resending a key or requesting a seat. After restart
// the returned binding may be used to request a fresh Heartbeat. Only
// Heartbeat and Authorize can establish access, never this display result.
func (c *Client) Subscription(ctx context.Context, ref device.SoftwareRef) (device.Subscription, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero device.Subscription
	if ref.InstallationID == "" || ref.ReleaseID == "" {
		return zero, device.ErrInvalid
	}
	sent := c.observe(c.now())
	// Missing limits must not be interpreted as an unlimited subscription.
	v := device.Subscription{BindingLimit: -1, SeatLimit: -1, SeatUntil: -1}
	if err := c.invokeLocked(ctx, "subscription", ref, &v); err != nil {
		return zero, err
	}
	if !validSubscription(v, ref, sent, c.observe(c.now())) {
		c.forget()
		return zero, device.ErrInvalid
	}
	if w, ok := c.windows[ref.InstallationID]; ok && (w.binding != v.Binding || w.until > v.SeatUntil) {
		delete(c.windows, ref.InstallationID)
	}
	return v, nil
}

func validSubscription(v device.Subscription, ref device.SoftwareRef, sent, received int64) bool {
	if v.SoftwareRef != ref || v.BindingID == "" || v.BindingGeneration <= 0 ||
		sent > received || v.AsOf < sent-device.FutureSkew.Milliseconds() || v.AsOf > received+device.Lifetime.Milliseconds() ||
		v.ActivatedAt <= 0 || v.ActivatedAt > v.AsOf || v.ExpiresAt < v.ActivatedAt || v.ExpiresAt > 253402300799999 ||
		v.BindingLimit < 0 || v.BindingLimit > 2147483647 || v.SeatLimit < 0 || v.SeatLimit > 2147483647 ||
		len(v.Entitlements) == 0 || len(v.Entitlements) > 128 {
		return false
	}
	seen := make(map[string]bool, len(v.Entitlements))
	for _, key := range v.Entitlements {
		if !featureKey.MatchString(key) || seen[key] {
			return false
		}
		seen[key] = true
	}
	if v.ExpiresAt <= v.AsOf {
		return v.State == "expired" && v.SeatUntil == 0
	}
	return v.State == "active" && (v.SeatUntil == 0 || v.SeatUntil > v.AsOf &&
		v.SeatUntil <= v.ExpiresAt && v.SeatUntil-v.AsOf <= device.SeatLifetime.Milliseconds())
}
