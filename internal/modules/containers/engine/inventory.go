package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

var ErrUnsafe = errors.New("incomplete or changing container inventory")

type state struct {
	Status, Error, StartedAt, FinishedAt         string
	Running, Paused, Restarting, Dead, OOMKilled *bool
	ExitCode                                     *int
	Health                                       struct{ Status string }
}

func (s state) known() bool {
	if s.Running == nil || s.Paused == nil || s.Restarting == nil || s.Dead == nil || s.OOMKilled == nil || s.ExitCode == nil ||
		*s.Dead || *s.Paused || *s.Restarting || s.Error != "" {
		return false
	}
	start, err := time.Parse(time.RFC3339Nano, s.StartedAt)
	end, e := time.Parse(time.RFC3339Nano, s.FinishedAt)
	if err != nil || e != nil {
		return false
	}
	switch s.Status {
	case "running":
		return *s.Running && !start.IsZero()
	case "exited":
		return !*s.Running && !start.IsZero() && !end.Before(start)
	case "created":
		return !*s.Running && start.IsZero() && end.IsZero()
	}
	return false
}

type mounted struct {
	Type, Name, Driver, Source, Destination string
	RW                                      *bool
}
type volumeOptions struct {
	NoCopy       bool
	Subpath      string          `json:",omitempty"`
	DriverConfig json.RawMessage `json:",omitempty"`
}
type mountRequest struct {
	Type, Source, Target string
	ReadOnly             bool
	VolumeOptions        *volumeOptions
}
type hostConfig struct {
	Binds, Links, ExtraHosts, DNS, DNSOptions, DNSSearch                   []string
	PublishAllPorts                                                        bool
	Sysctls                                                                map[string]string
	Ulimits                                                                []json.RawMessage
	PortBindings                                                           map[string][]portBinding
	NetworkMode, PidMode, IpcMode, UTSMode, UsernsMode, CgroupnsMode       string
	Privileged, AutoRemove, ReadonlyRootfs                                 bool
	CapAdd, CapDrop, SecurityOpt, VolumesFrom, GroupAdd, DeviceCgroupRules []string
	Devices, DeviceRequests                                                []json.RawMessage
	RestartPolicy                                                          struct {
		Name              string
		MaximumRetryCount int `json:",omitempty"`
	}
	Mounts                                []mountRequest
	Tmpfs                                 map[string]string
	Memory, NanoCpus, CPUQuota, CPUShares int64
	PidsLimit                             *int64
	CpusetCpus                            string
}
type container struct {
	ownershipKnown, dependenciesKnown bool
	ID, Name, Image                   string
	RestartCount                      int
	NetworkSettings                   struct {
		Networks map[string]json.RawMessage
		Ports    map[string][]struct{ HostIP, HostPort string }
	}
	State  state
	Config struct {
		domain.Runtime
		Image                 string
		Tty, OpenStdin        bool
		Volumes, ExposedPorts map[string]struct{}
	}
	HostConfig hostConfig
	Mounts     []mounted
}
type volume struct {
	Name, Driver, Scope, Mountpoint, CreatedAt string
	Options, Labels                            map[string]string
}

// List and inspect can encode empty maps as either {} or null.
func (v volume) normalized() volume {
	if len(v.Labels) == 0 {
		v.Labels = nil
	}
	if len(v.Options) == 0 {
		v.Options = nil
	}
	return v
}
func (v volume) local() bool {
	return v.Driver == "local" && v.Scope == "local" && v.CreatedAt != "" && v.Mountpoint != "" && len(v.Options) == 0
}

func (c *Client) inspect(ctx context.Context, id string) (container, error) {
	var x container
	if !domain.ContainerID.MatchString(id) && !domain.Name.MatchString(id) {
		return x, ErrUnsafe
	}
	if err := c.read(ctx, "/containers/"+id+"/json", (*inspectedContainer)(&x)); err != nil {
		return container{}, err
	}
	x.Name = strings.TrimPrefix(x.Name, "/")
	if !domain.ContainerID.MatchString(x.ID) || id != x.ID && id != x.Name || !domain.Digest(x.Image) || x.Mounts == nil || x.State.Status == "" {
		return container{}, ErrUnsafe
	}
	return x, nil
}

func (c *Client) ids(ctx context.Context) (map[string]string, error) {
	var rows []struct{ ID, State string }
	if c.read(ctx, "/containers/json?all=1", &rows) != nil || rows == nil || len(rows) > 512 {
		return nil, ErrUnsafe
	}
	out := map[string]string{}
	for _, r := range rows {
		if !domain.ContainerID.MatchString(r.ID) || r.State == "" || out[r.ID] != "" {
			return nil, ErrUnsafe
		}
		out[r.ID] = r.State
	}
	return out, nil
}

type inventory struct {
	all     []container
	volumes map[string]volume
}

// Do not cache inspections. The list may be stale even in a single request:
// compare the complete set and states again after all per-container reads.
func (c *Client) scan(ctx context.Context) (inventory, error) {
	var out inventory
	if err := c.check(ctx); err != nil {
		return out, err
	}
	ids, err := c.ids(ctx)
	if err != nil {
		return out, err
	}
	for id, status := range ids {
		v, err := c.inspect(ctx, id)
		if err != nil || v.ID != id || v.State.Status != status {
			return inventory{}, ErrUnsafe
		}
		out.all = append(out.all, v)
	}
	slices.SortFunc(out.all, func(a, b container) int { return strings.Compare(a.ID, b.ID) })
	var reply struct {
		Volumes  []volume
		Warnings []string
	}
	if c.read(ctx, "/volumes", &reply) != nil || len(reply.Warnings) != 0 || len(reply.Volumes) > 1024 {
		return inventory{}, ErrUnsafe
	}
	out.volumes = map[string]volume{}
	for _, v := range reply.Volumes {
		if v.Name == "" || out.volumes[v.Name].Name != "" {
			return inventory{}, ErrUnsafe
		}
		out.volumes[v.Name] = v.normalized()
	}
	after, err := c.ids(ctx)
	if err != nil || !reflect.DeepEqual(ids, after) || c.check(ctx) != nil {
		return inventory{}, ErrUnsafe
	}
	return out, nil
}

// Projections exclude arguments, environment and label values, health
// output, host paths and credentials. The API never exposes inspect JSON.
type Attachment struct {
	Type, Name, Destination, Access string
}
type Item struct {
	Standalone                                                         bool
	Config                                                             *api.ContainerConfig
	Ports                                                              []string
	RestartCount, ExitCode                                             int
	StartedAt, FinishedAt                                              int64
	AutoRemove                                                         bool
	ID, Name, Image, State, Health, User, WorkingDir, Network, Restart string
	ReadOnly, Privileged                                               bool
	Arguments, Environment                                             int
	Mounts                                                             []Attachment
}
type ImageItem struct {
	Layers          []string
	Size, CreatedAt int64
	ID, Platform    string
	Tags, Digests   []string
}
type VolumeItem struct {
	Name, Driver, Identity string
	Local, Managed         bool
}
type Inventory struct {
	Containers []Item
	Images     []ImageItem
	Volumes    []VolumeItem
}

func at(value string) int64 {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func port(value string) bool {
	n, err := strconv.ParseUint(value, 10, 16)
	return err == nil && n > 0
}

// Only project published ports. Never include the daemon's network
// configuration, sandbox paths, aliases or private environment values.
func (x container) published() []string {
	var ports []string
	for key, bindings := range x.NetworkSettings.Ports {
		number, proto, _ := strings.Cut(key, "/")
		if !port(number) || (proto != "tcp" && proto != "udp" && proto != "sctp") {
			continue
		}
		for _, b := range bindings {
			ip := net.ParseIP(b.HostIP)
			if ip != nil && port(b.HostPort) {
				ports = append(ports, net.JoinHostPort(ip.String(), b.HostPort)+" → "+key)
			}
		}
	}
	slices.Sort(ports)
	return ports
}

func (c *Client) Inventory(ctx context.Context) (Inventory, error) {
	var result Inventory
	v, err := c.scan(ctx)
	if err != nil {
		return result, err
	}
	links := v.containerLinks()
	for _, x := range v.all {
		item := Item{Standalone: links.free(x), Config: x.metadata(), ID: x.ID, Name: x.Name, Image: x.Image, State: x.State.Status, Health: x.State.Health.Status,
			Ports: x.published(), RestartCount: x.RestartCount, StartedAt: at(x.State.StartedAt), FinishedAt: at(x.State.FinishedAt), AutoRemove: x.HostConfig.AutoRemove,
			User: x.Config.User, WorkingDir: x.Config.WorkingDir, Network: x.HostConfig.NetworkMode, Restart: x.HostConfig.RestartPolicy.Name,
			ReadOnly: x.HostConfig.ReadonlyRootfs, Privileged: x.HostConfig.Privileged, Arguments: len(x.Config.Cmd) + len(x.Config.Entrypoint), Environment: len(x.Config.Env)}
		if x.State.ExitCode != nil {
			item.ExitCode = *x.State.ExitCode
		}
		for _, m := range x.Mounts {
			mode := "unknown"
			if m.RW != nil {
				mode = "ro"
				if *m.RW {
					mode = "rw"
				}
			}
			item.Mounts = append(item.Mounts, Attachment{m.Type, m.Name, m.Destination, mode})
		}
		result.Containers = append(result.Containers, item)
	}
	for _, vol := range v.volumes {
		item := VolumeItem{Name: vol.Name, Driver: vol.Driver, Local: vol.local(), Managed: len(vol.Labels) > 0 || strings.HasPrefix(vol.Name, "matrestra-")}
		// Expose no mountpoint, options or labels. An eligible volume's
		// generation can be checked against PlanVolume before recording a plan.
		if item.Local && !item.Managed {
			item.Identity = fingerprint(vol.normalized())
		}
		result.Volumes = append(result.Volumes, item)
	}
	slices.SortFunc(result.Volumes, func(a, b VolumeItem) int { return strings.Compare(a.Name, b.Name) })
	var images []struct{ ID string }
	if c.read(ctx, "/images/json", &images) != nil || images == nil || len(images) > 512 {
		return Inventory{}, ErrUnsafe
	}
	for _, row := range images {
		var info ImageInfo
		if !domain.Digest(row.ID) || c.read(ctx, "/images/"+row.ID+"/json", &info) != nil || info.ID != row.ID {
			return Inventory{}, ErrUnsafe
		}
		p := info.OS + "/" + info.Architecture
		if info.Variant != "" {
			p += "/" + info.Variant
		}
		layers := []string{}
		for _, id := range info.RootFS.Layers {
			if domain.Digest(id) {
				layers = append(layers, id)
			}
		}
		result.Images = append(result.Images, ImageItem{Layers: layers, ID: info.ID, Platform: p, Tags: info.RepoTags, Digests: info.RepoDigests, Size: info.Size, CreatedAt: at(info.Created)})
	}
	return result, nil
}
