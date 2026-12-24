package terminal

import (
	"context"

	"github.com/Yui100901/matrestra/protocol/device"
)

// PullAction is an explicit poll, never a retry of a previously issued
// command. A nil command with nil error means the queue was empty.
func (c *Client) PullAction(ctx context.Context) (*device.Command, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var reply device.ActionReply
	if err := c.invokeLocked(ctx, "action", device.ActionRequest{Mode: "pull"}, &reply); err != nil {
		return nil, err
	}
	if reply.Status != nil {
		return nil, device.ErrInvalid
	}
	v := reply.Command
	if v != nil && (!v.Valid() || v.DeviceID != c.identity.ID || v.Generation != c.generation || v.Capability != c.identity.Capability || v.Deadline <= c.now().UnixMilli()) {
		return nil, device.ErrInvalid
	}
	return v, nil
}

func (c *Client) action(ctx context.Context, q device.ActionRequest, id string) (device.ActionState, error) {
	if !q.Valid() {
		return device.ActionState{}, device.ErrInvalid
	}
	var reply device.ActionReply
	if err := c.invoke(ctx, "action", q, &reply); err != nil {
		return device.ActionState{}, err
	}
	if reply.Command != nil || reply.Status == nil || !reply.Status.Valid(id) {
		return device.ActionState{}, device.ErrInvalid
	}
	return *reply.Status, nil
}

func (c *Client) ReceiveAction(ctx context.Context, r device.ActionRef) (device.ActionState, error) {
	return c.action(ctx, device.ActionRequest{Mode: "received", Received: &r}, r.OperationID)
}
func (c *Client) ReportResult(ctx context.Context, v device.ActionResult) (device.ActionState, error) {
	return c.action(ctx, device.ActionRequest{Mode: "result", Result: &v}, v.OperationID)
}
func (c *Client) QueryAction(ctx context.Context, id string) (device.ActionState, error) {
	return c.action(ctx, device.ActionRequest{Mode: "query", OperationID: id}, id)
}
