package engine

import (
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

const (
	composeStackLabel   = "com.docker.compose.project"
	composeServiceLabel = "com.docker.compose.service"
	composeManagerLabel = "io.matrestra.compose.managed"
	composeProjectLabel = "io.matrestra.compose.project"
	composeSpecLabel    = "io.matrestra.compose.configuration"
)

// A state observation is private to one guarded connection. Its immutable
// part remains comparable across a controlled stop/rename/start. The receipt
// also binds the process generation and effective network attachments.
type composeView struct {
	container
	fixed, revision string
}

func (v composeView) health() string {
	if v.State.Status != "running" {
		return ""
	}
	if v.metadata().Healthcheck {
		if v.State.Health.Status != "healthy" {
			return ""
		}
		return "healthy"
	}
	if v.State.Health.Status != "" {
		return ""
	}
	return "running"
}

func (v composeView) instance() ComposeInstance {
	return ComposeInstance{
		Service: v.Config.Labels[composeServiceLabel], Name: v.Name, ID: v.ID, Image: v.Image,
		Operation: v.Config.Labels[ownerKey], Configuration: v.revision, Health: v.health(),
	}
}

func (r *composeRun) restricted(x container, service string) bool {
	h := x.HostConfig
	if !x.State.known() || x.Config.Tty || x.Config.OpenStdin || len(x.Config.Entrypoint)+len(x.Config.Cmd) == 0 ||
		h.NetworkMode != r.plan.NetworkName() && h.NetworkMode != "none" || h.Privileged || h.AutoRemove || h.PublishAllPorts ||
		h.PidMode != "" || h.UTSMode != "" || h.UsernsMode != "" || h.IpcMode != "private" || h.CgroupnsMode != "private" ||
		h.RestartPolicy.Name != "" && h.RestartPolicy.Name != "no" ||
		len(h.CapDrop) != 1 || !strings.EqualFold(h.CapDrop[0], "ALL") || len(h.SecurityOpt) != 1 ||
		len(h.CapAdd)+len(h.Binds)+len(h.Links)+len(h.VolumesFrom)+len(h.Tmpfs)+len(h.Devices)+len(h.DeviceRequests)+
			len(h.DeviceCgroupRules)+len(h.GroupAdd)+len(h.Sysctls)+len(h.ExtraHosts)+len(h.DNS)+len(h.DNSOptions)+len(h.DNSSearch) > 0 {
		return false
	}
	switch h.SecurityOpt[0] {
	case "no-new-privileges", "no-new-privileges=true", "no-new-privileges:true":
	default:
		return false
	}
	for name := range x.NetworkSettings.Networks {
		if name != h.NetworkMode {
			return false
		}
	}
	if h.NetworkMode == "none" {
		if len(h.PortBindings) > 0 {
			return false
		}
	} else if x.State.Status == "running" {
		var endpoint composeEndpoint
		if json.Unmarshal(x.NetworkSettings.Networks[h.NetworkMode], &endpoint) != nil || !domain.ContainerID.MatchString(endpoint.NetworkID) ||
			r.network != "" && endpoint.NetworkID != r.network || !slices.Contains(endpoint.Aliases, service) {
			return false
		}
		// Once an existing instance attests to a resource, a missing or
		// replaced resource in the subsequent inventory is never a new one.
		r.network = endpoint.NetworkID
	}
	for _, m := range h.Mounts {
		if m.Type != "volume" || m.VolumeOptions == nil || !m.VolumeOptions.NoCopy || !m.VolumeOptions.local() {
			return false
		}
	}
	if x.State.Status != "running" {
		return true
	}
	// Exposed image ports without a host binding show up as null entries.
	for key, list := range x.NetworkSettings.Ports {
		if len(h.PortBindings[key]) != len(list) {
			return false
		}
	}
	for key, list := range h.PortBindings {
		live := x.NetworkSettings.Ports[key]
		if len(live) != len(list) {
			return false
		}
		for _, port := range list {
			if !slices.ContainsFunc(live, func(b struct{ HostIP, HostPort string }) bool {
				return b.HostIP == port.HostIP && b.HostPort == port.HostPort
			}) {
				return false
			}
		}
	}
	return true
}

func (r *composeRun) observe(ctx context.Context, s *composeSwitch, id string) (composeView, error) {
	x, err := r.client.inspect(ctx, id)
	if err != nil {
		return composeView{}, err
	}
	labels := x.Config.Labels
	if !r.restricted(x, s.spec.Name) || labels[composeManagerLabel] != "1" || labels[composeProjectLabel] != r.plan.Project ||
		labels[composeStackLabel] != r.plan.Stack || labels[composeServiceLabel] != s.spec.Name ||
		!operation.MatchString(labels[ownerKey]) || labels[digestKey] != x.Image || !domain.Digest(labels[composeSpecLabel]) {
		return composeView{}, ErrConflict
	}
	if _, err = x.mounts(); err != nil || len(x.Mounts) != len(x.HostConfig.Mounts) {
		return composeView{}, ErrConflict
	}
	// Docker need not return the resolved mount list in request order.
	slices.SortFunc(x.Mounts, func(a, b mounted) int { return strings.Compare(a.Destination, b.Destination) })
	var volumes []volume
	for _, m := range x.Mounts {
		var v volume
		if r.client.read(ctx, "/volumes/"+m.Name, &v) != nil || !v.local() || v.Name != m.Name || v.Mountpoint != m.Source ||
			!r.plan.manages(v.Labels) || r.volumes[v.Name] != "" && r.volumes[v.Name] != fingerprint(v.normalized()) {
			return composeView{}, ErrConflict
		}
		v = v.normalized()
		r.volumes[v.Name] = fingerprint(v)
		volumes = append(volumes, v)
	}
	fixed := fingerprint([]any{x.ID, x.Image, x.Config, x.HostConfig, x.Mounts, volumes})
	rev := fingerprint([]any{fixed, x.Name, x.State.Status, x.State.StartedAt, x.State.FinishedAt, x.RestartCount, x.NetworkSettings})
	return composeView{x, fixed, rev}, nil
}

func (r *composeRun) candidate(ctx context.Context, s *composeSwitch) (composeView, error) {
	v, err := r.observe(ctx, s, s.id)
	if err != nil {
		return composeView{}, err
	}
	x := v.container
	q := s.request
	if x.ID != s.id || x.Image != q.Image || x.Name != s.next && x.Name != s.name ||
		!owned(x, r.plan.Operation, q.Image) || x.Config.Labels[composeSpecLabel] != q.Labels[composeSpecLabel] ||
		x.HostConfig.NetworkMode != q.HostConfig.NetworkMode || x.HostConfig.ReadonlyRootfs != q.HostConfig.ReadonlyRootfs ||
		s.fixed != "" && v.fixed != s.fixed || x.Config.User != s.user ||
		!slices.Equal(x.Config.Cmd, s.runtime.Cmd) || !slices.Equal(x.Config.Entrypoint, s.runtime.Entrypoint) ||
		!reflect.DeepEqual(x.Config.Healthcheck, s.runtime.Healthcheck) ||
		!maps.EqualFunc(x.HostConfig.PortBindings, q.HostConfig.PortBindings, slices.Equal[[]portBinding]) {
		return composeView{}, ErrConflict
	}
	env := map[string]string{}
	for _, line := range x.Config.Env {
		k, _, ok := strings.Cut(line, "=")
		if !ok || env[k] != "" {
			return composeView{}, ErrConflict
		}
		env[k] = line
	}
	for _, line := range q.Env {
		k, _, _ := strings.Cut(line, "=")
		if env[k] != line {
			return composeView{}, ErrConflict
		}
	}
	_, mounts, _ := s.spec.launch().parse()
	actual, err := x.mounts()
	if err != nil || !slices.Equal(actual, mounts) {
		return composeView{}, ErrConflict
	}
	if len(mounts) > 0 {
		_, stamp, err := r.client.launchSpec(ctx, s.target, s.spec.launch())
		if err != nil || s.stamp != stamp {
			return composeView{}, ErrConflict
		}
	}
	return v, nil
}

// Account for every member, including stopped containers and orphaned
// candidates. No label selector is ever used as the target of a write.
func (r *composeRun) members(ctx context.Context, want map[string]bool) error {
	filter := "{\"label\":[\"" + composeStackLabel + "=" + r.plan.Stack + "\"]}"
	var rows []struct {
		ID     string
		Labels map[string]string
	}
	if r.client.read(ctx, "/containers/json?all=1&filters="+url.QueryEscape(filter), &rows) != nil || rows == nil || len(rows) != len(want) {
		return ErrConflict
	}
	for _, row := range rows {
		if !want[row.ID] || row.Labels[composeProjectLabel] != r.plan.Project || row.Labels[composeStackLabel] != r.plan.Stack || row.Labels[composeManagerLabel] != "1" {
			return ErrConflict
		}
		delete(want, row.ID)
	}
	return nil
}
