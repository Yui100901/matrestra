package engine

import (
	"context"
	"net"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

var displayKey = regexp.MustCompile("^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$")
var displayImage = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.:/-]{0,245}(@sha256:[0-9a-f]{64})?$")

func readable(value string) string {
	if displayKey.MatchString(value) {
		return value
	}
	return ""
}

// The UI receives metadata, never raw argument strings, endpoint aliases,
// host paths, health output, environment values or arbitrary label values.
func (x container) metadata() *api.ContainerConfig {
	cfg := &api.ContainerConfig{
		Project:     readable(x.Config.Labels["com.docker.compose.project"]),
		Service:     readable(x.Config.Labels["com.docker.compose.service"]),
		Environment: []string{}, Labels: []string{}, Networks: []string{}, PortBindings: []string{},
		TTY: x.Config.Tty, OpenStdin: x.Config.OpenStdin, Memory: x.HostConfig.Memory, NanoCPUs: x.HostConfig.NanoCpus,
		Healthcheck: x.Config.Healthcheck != nil && len(x.Config.Healthcheck.Test) > 0 && x.Config.Healthcheck.Test[0] != "NONE",
		Blocked:     x.recreationBlock(),
	}
	if restart := x.HostConfig.RestartPolicy; restart.Name == "on-failure" && restart.MaximumRetryCount > 0 {
		cfg.RestartMaxRetry = restart.MaximumRetryCount
	}
	if displayImage.MatchString(x.Config.Image) {
		cfg.ImageRef = x.Config.Image
	}
	if len(x.Config.Entrypoint) > 0 {
		cfg.Entry = readable(path.Base(x.Config.Entrypoint[0]))
	}
	for _, entry := range x.Config.Env {
		if name, _, ok := strings.Cut(entry, "="); ok && envKey.MatchString(name) && len(name) <= 128 {
			cfg.Environment = append(cfg.Environment, name)
		}
	}
	for key := range x.Config.Labels {
		if readable(key) != "" && !strings.HasPrefix(key, "io.matrestra.") {
			cfg.Labels = append(cfg.Labels, key)
		}
	}
	for name := range x.NetworkSettings.Networks {
		if readable(name) != "" {
			cfg.Networks = append(cfg.Networks, name)
		}
	}
	for key, all := range x.HostConfig.PortBindings {
		n, proto, _ := strings.Cut(key, "/")
		if !port(n) || (proto != "tcp" && proto != "udp" && proto != "sctp") {
			continue
		}
		for _, v := range all {
			ip := v.HostIP
			if ip == "" {
				ip = "0.0.0.0"
			}
			if net.ParseIP(ip) != nil && port(v.HostPort) {
				cfg.PortBindings = append(cfg.PortBindings, net.JoinHostPort(ip, v.HostPort)+":"+key)
			}
		}
	}
	slices.Sort(cfg.Networks)
	slices.Sort(cfg.Environment)
	slices.Sort(cfg.Labels)
	slices.Sort(cfg.PortBindings)
	return cfg
}

func (x container) recreationBlock() string {
	h := x.HostConfig
	if !x.State.known() || x.State.Status == "created" {
		return "state"
	}
	if !domain.Name.MatchString(x.Name) || strings.HasPrefix(x.Name, "matrestra-old-") || strings.HasPrefix(x.Name, "matrestra-next-") {
		return "reserved"
	}
	if h.PidMode != "" || h.IpcMode != "" && h.IpcMode != "private" || h.UTSMode != "" || h.UsernsMode != "" || h.CgroupnsMode != "" && h.CgroupnsMode != "private" || len(h.GroupAdd)+len(h.Sysctls)+len(h.Ulimits) > 0 {
		return "security"
	}
	for _, opt := range h.SecurityOpt {
		if opt != "no-new-privileges" && opt != "no-new-privileges=true" && opt != "no-new-privileges:true" {
			return "security"
		}
	}
	if h.Privileged || h.AutoRemove || len(h.CapAdd)+len(h.Devices)+len(h.DeviceRequests)+len(h.DeviceCgroupRules)+len(h.VolumesFrom) > 0 {
		return "security"
	}
	if h.PublishAllPorts || len(h.Links)+len(h.ExtraHosts)+len(h.DNS)+len(h.DNSOptions)+len(h.DNSSearch) > 0 {
		return "network"
	}
	if h.NetworkMode != "bridge" && h.NetworkMode != "none" && h.NetworkMode != "default" || len(x.NetworkSettings.Networks) > 1 {
		return "network"
	}
	if _, err := x.mounts(); err != nil || len(x.Mounts) != len(h.Mounts) || len(h.Binds)+len(h.Tmpfs) > 0 {
		return "mount"
	}
	if h.RestartPolicy.Name != "" && h.RestartPolicy.Name != "no" && h.RestartPolicy.Name != "unless-stopped" {
		return "restart"
	}
	return ""
}

// Some restricted Docker proxies omit one or more supplementary endpoints.
// Make partial coverage explicit without losing the verified inventory.
func (c *Client) Report(ctx context.Context) api.DockerReport {
	r := api.DockerReport{ObservedAt: time.Now().UnixMilli(), Images: []api.DockerUsage{}, Volumes: []api.DockerUsage{}, Networks: []api.DockerNetwork{}, Unavailable: []string{}}
	var version struct{ Version string }
	if c.read(ctx, "/version", &version) == nil && readable(version.Version) != "" {
		r.Version = version.Version
	} else {
		r.Unavailable = append(r.Unavailable, "version")
	}
	var networks []struct {
		Name, Driver string
		IPAM         struct{ Config []struct{ Subnet string } }
	}
	if c.read(ctx, "/networks", &networks) != nil || networks == nil {
		r.Unavailable = append(r.Unavailable, "networks")
	} else {
		for _, v := range networks {
			if readable(v.Name) == "" {
				continue
			}
			n := api.DockerNetwork{Name: v.Name, Driver: readable(v.Driver), Subnets: []string{}}
			for _, p := range v.IPAM.Config {
				if _, network, err := net.ParseCIDR(p.Subnet); err == nil {
					n.Subnets = append(n.Subnets, network.String())
				}
			}
			r.Networks = append(r.Networks, n)
		}
	}
	// Missing counters mean "unknown", never an explicit zero references.
	measurement := func(v *int64) int64 {
		if v == nil {
			return -1
		}
		return *v
	}
	var usage struct {
		Images []struct {
			ID                           string
			Size, SharedSize, Containers *int64
		}
		Volumes []struct {
			Name      string
			UsageData *struct{ Size, RefCount *int64 }
		}
	}
	if c.read(ctx, "/system/df?type=image&type=volume", &usage) != nil || usage.Images == nil && usage.Volumes == nil {
		r.Unavailable = append(r.Unavailable, "usage")
	} else {
		for _, img := range usage.Images {
			if domain.Digest(img.ID) {
				r.Images = append(r.Images, api.DockerUsage{ID: img.ID, Bytes: measurement(img.Size), Shared: measurement(img.SharedSize), References: measurement(img.Containers)})
			}
		}
		for _, vol := range usage.Volumes {
			if vol.UsageData != nil && domain.Name.MatchString(vol.Name) {
				r.Volumes = append(r.Volumes, api.DockerUsage{ID: vol.Name, Bytes: measurement(vol.UsageData.Size), References: measurement(vol.UsageData.RefCount)})
			}
		}
	}
	return r
}
