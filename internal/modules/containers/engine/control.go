package engine

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Process identifies the exact Docker process generation observed during
// preview. No private runtime configuration is stored in the operation.
type Process struct {
	ID, Name, Image, Status, Generation, StartedAt string
}

var ErrProcessChanged = errors.New("container changed before dispatch")

func (c *Client) PlanControl(ctx context.Context, id, action string) (Process, error) {
	if !domain.ContainerID.MatchString(id) {
		return Process{}, ErrUnsafe
	}
	x, err := c.inspect(ctx, id)
	if err != nil || x.ID != id || x.Name == "" || !x.State.known() || x.HostConfig.AutoRemove {
		return Process{}, ErrUnsafe
	}
	switch action {
	case "start":
		if x.State.Status != "exited" && x.State.Status != "created" {
			return Process{}, ErrUnsafe
		}
	case "stop", "restart":
		if x.State.Status != "running" {
			return Process{}, ErrUnsafe
		}
	default:
		return Process{}, ErrUnsafe
	}
	// Include the mutable resources, port mapping and mounts in the
	// snapshot, but exclude transient health checks.
	raw, err := json.Marshal([]any{x.State.StartedAt, x.State.FinishedAt, x.RestartCount, x.HostConfig, x.NetworkSettings.Ports, x.Mounts})
	if err != nil {
		return Process{}, ErrUnsafe
	}
	return Process{ID: id, Name: x.Name, Image: x.Image, Status: x.State.Status, Generation: domain.Sum(raw), StartedAt: x.State.StartedAt}, nil
}

func (c *Client) Control(ctx context.Context, before Process, action string) (string, error) {
	live, err := c.PlanControl(ctx, before.ID, action)
	if err != nil || live != before {
		return "", ErrProcessChanged
	}
	route := "/containers/" + before.ID + "/" + action
	if action != "start" {
		route += "?t=15"
	}
	if err := c.change(ctx, "POST", route, nil, nil); err != nil {
		return "", err
	}
	x, err := c.inspect(ctx, before.ID)
	if err != nil || x.ID != before.ID || x.Name != before.Name || x.Image != before.Image || !x.State.known() || c.check(ctx) != nil {
		return "", ErrReply
	}
	if action == "stop" {
		if x.State.Status != "exited" {
			return "", ErrReply
		}
	} else if x.State.Status != "running" || at(x.State.StartedAt) == 0 {
		return "", ErrReply
	}
	// A successful status code alone does not prove a new process.
	if action != "stop" && before.StartedAt == x.State.StartedAt {
		return "", ErrReply
	}
	return x.State.Status, nil
}
