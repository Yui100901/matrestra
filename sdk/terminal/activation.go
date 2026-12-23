package terminal

import (
	"context"

	"github.com/Yui100901/matrestra/protocol/device"
)

// Activate returns a binding, not an occupied seat. Retry with the same
// input after a lost reply. The client never keeps the license key.
func (c *Client) Activate(ctx context.Context, in device.Activation) (device.Activated, error) {
	var result device.Activated
	if err := c.Invoke(ctx, "activate", in, &result); err != nil {
		return device.Activated{}, err
	}
	if result.BindingID == "" || result.Generation <= 0 || result.ExpiresAt <= c.now().UnixMilli() {
		return device.Activated{}, device.ErrInvalid
	}
	return result, nil
}
