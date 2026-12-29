package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Empty labels and links are valid. An inspect reply which omits the fields
// cannot establish absence of ownership or references. Keep presence bits
// internal, without retaining raw inspect data in the inventory or plan.
type inspectedContainer container

func (v *inspectedContainer) UnmarshalJSON(raw []byte) error {
	if err := json.Unmarshal(raw, (*container)(v)); err != nil {
		return err
	}
	var evidence struct {
		Config          struct{ Labels json.RawMessage }
		NetworkSettings struct{ Networks json.RawMessage }
		HostConfig      struct {
			AutoRemove                    *bool
			Links, VolumesFrom            json.RawMessage
			NetworkMode, PidMode, IpcMode *string
		}
	}
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return err
	}
	h := evidence.HostConfig
	v.ownershipKnown = len(evidence.Config.Labels) != 0 && h.AutoRemove != nil
	v.dependenciesKnown = len(evidence.NetworkSettings.Networks) != 0 && len(h.Links) != 0 && len(h.VolumesFrom) != 0 && h.NetworkMode != nil && h.PidMode != nil && h.IpcMode != nil
	return nil
}

func StandaloneName(name string) bool {
	return domain.Name.MatchString(name) && !domain.ContainerID.MatchString(name) &&
		!strings.HasPrefix(strings.ToLower(name), "matrestra-")
}

// A link, --volumes-from or shared namespace ties both ends together.
// Remember names even when an external tool has removed the original peer.
type containerLinks map[string]bool

func (v inventory) containerLinks() containerLinks {
	refs := containerLinks{}
	for _, x := range v.all {
		if !refs.collect(x) {
			return nil
		}
	}
	return refs
}

func (refs containerLinks) collect(x container) bool {
	if !x.dependenciesKnown {
		return false
	}
	add := func(ref string) {
		ref = strings.TrimPrefix(strings.TrimPrefix(ref, "container:"), "/")
		source, _, _ := strings.Cut(ref, ":")
		refs[x.ID], refs[source] = true, true
	}
	for _, ref := range x.HostConfig.Links {
		add(ref)
	}
	for _, ref := range x.HostConfig.VolumesFrom {
		add(ref)
	}
	for _, mode := range []string{x.HostConfig.NetworkMode, x.HostConfig.IpcMode, x.HostConfig.PidMode} {
		if ref, ok := strings.CutPrefix(mode, "container:"); ok {
			add(ref)
		}
	}
	for _, raw := range x.NetworkSettings.Networks {
		var endpoint *struct{ Links []string }
		if json.Unmarshal(raw, &endpoint) != nil || endpoint == nil {
			return false
		}
		for _, ref := range endpoint.Links {
			add(ref)
		}
	}
	return !refs[""]
}

func (links containerLinks) free(x container) bool {
	if links == nil || !x.ownershipKnown || !x.State.known() || x.HostConfig.AutoRemove ||
		!StandaloneName(x.Name) || links[x.Name] || links[x.ID] {
		return false
	}
	for ref := range links {
		if strings.HasPrefix(x.ID, ref) {
			return false
		}
	}
	for key := range x.Config.Labels {
		key = strings.ToLower(key)
		for _, prefix := range []string{"io.matrestra.", "matrestra.", "com.docker.compose.", "com.docker.swarm.", "com.docker.stack.", "io.podman.compose.", "io.kubernetes."} {
			if strings.HasPrefix(key, prefix) {
				return false
			}
		}
	}
	return true
}

func validStandalone(action, name, status, next string) bool {
	switch action {
	case "rename":
		return (status == "running" || status == "exited" || status == "created") && StandaloneName(next) && name != next
	case "remove_container":
		return status == "exited" && next == ""
	}
	return false
}

func (c *Client) PlanStandalone(ctx context.Context, id, action, next string) (Process, error) {
	if !domain.ContainerID.MatchString(id) {
		return Process{}, ErrUnsafe
	}
	v, err := c.scan(ctx)
	if err != nil {
		return Process{}, err
	}
	links := v.containerLinks()
	for _, x := range v.all {
		if x.ID != id {
			continue
		}
		if !links.free(x) || !validStandalone(action, x.Name, x.State.Status, next) ||
			next != "" && (links[next] || !c.available(ctx, next)) {
			return Process{}, ErrUnsafe
		}
		// Network endpoint links can change without a process restart.
		// Keep incoming references from the inventory and also check the
		// fresh target's outgoing references before accepting the plan.
		current, err := c.inspect(ctx, id)
		if err != nil || current.ID != id || !links.collect(current) || !links.free(current) ||
			current.Name != x.Name || generation(current) != generation(x) {
			return Process{}, ErrProcessChanged
		}
		return Process{ID: id, Name: x.Name, Image: x.Image, Status: x.State.Status, StartedAt: x.State.StartedAt, Generation: generation(x)}, nil
	}
	return Process{}, ErrMissing
}

// Standalone never stops a running container or removes volumes. Dispatch
// only by full ID and never repeat a mutation to recover a missed receipt.
func (c *Client) Standalone(ctx context.Context, before Process, action, next string, lookup bool) (string, error) {
	if !domain.ContainerID.MatchString(before.ID) || !StandaloneName(before.Name) || !domain.Digest(before.Image) ||
		!domain.Digest(before.Generation) || !validStandalone(action, before.Name, before.Status, next) {
		return "", ErrUnsafe
	}
	if !lookup {
		live, err := c.PlanStandalone(ctx, before.ID, action, next)
		if err != nil || live != before {
			return "", ErrProcessChanged
		}
		if action == "rename" {
			err = c.rename(ctx, before.ID, next)
		} else {
			err = c.change(ctx, "DELETE", "/containers/"+before.ID, nil, nil)
		}
		if err != nil {
			return "", err
		}
	}
	if err := c.check(ctx); err != nil || !c.available(ctx, before.Name) {
		return "", ErrReply
	}
	x, err := c.inspect(ctx, before.ID)
	if action == "remove_container" {
		if !errors.Is(err, ErrMissing) {
			return "", ErrReply
		}
		ids, err := c.ids(ctx)
		if err != nil || ids[before.ID] != "" || c.check(ctx) != nil {
			return "", ErrReply
		}
		return "removed", nil
	}
	if err != nil || !x.ownershipKnown || !x.State.known() || x.Name != next || x.ID != before.ID || generation(x) != before.Generation || c.check(ctx) != nil {
		return "", ErrReply
	}
	return x.State.Status, nil
}
