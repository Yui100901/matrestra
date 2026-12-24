package terminal

import (
	"context"
	"github.com/Yui100901/matrestra/protocol/device"
)

// ReportProperty sends one scalar, leaving other keys unchanged. A transport
// error does not imply that the observation was rejected. Reuse the same
// Observation (including ID, time and sequence) to resolve a lost response.
func (c *Client) ReportProperty(ctx context.Context, v device.Observation) (device.Stored, error) {
	return c.report(ctx, "property", v)
}

// ReportEvent submits the event fields as a JSON object. It never selects
// the originating device, space or automation rule.
func (c *Client) ReportEvent(ctx context.Context, v device.Observation) (device.Stored, error) {
	return c.report(ctx, "event", v)
}
func (c *Client) report(ctx context.Context, op string, v device.Observation) (device.Stored, error) {
	var result device.Stored
	if !v.Valid() {
		return result, device.ErrInvalid
	}
	if err := c.Invoke(ctx, op, v, &result); err != nil {
		return device.Stored{}, err
	}
	if !result.Valid(op, v.ID) {
		return device.Stored{}, device.ErrInvalid
	}
	return result, nil
}
