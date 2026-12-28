package engine

import (
	"context"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Launch accepts the small set of controls exposed by the server console.
// No raw HostConfig, bind mounts, executable overrides or Docker URLs.
type Launch struct {
	Start                       bool
	Ports, Volumes, Environment []string
}

type portBinding struct {
	HostIP   string `json:"HostIp"`
	HostPort string
}
type launchRequest struct {
	Image, User  string
	Env          []string
	Labels       map[string]string
	ExposedPorts map[string]struct{}
	HostConfig   hostConfig
}

var envKey = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

func portNumber(v string) bool {
	n, err := strconv.Atoi(v)
	return err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == v
}
func splitPort(text string) (string, portBinding, bool) {
	value, proto, ok := strings.Cut(text, "/")
	if !ok {
		proto = "tcp"
	}
	parts := strings.Split(value, ":")
	if len(parts) == 2 {
		parts = append([]string{"127.0.0.1"}, parts...)
	}
	if len(parts) != 3 || (parts[0] != "127.0.0.1" && parts[0] != "0.0.0.0") ||
		(proto != "tcp" && proto != "udp") || !portNumber(parts[1]) || !portNumber(parts[2]) {
		return "", portBinding{}, false
	}
	return parts[2] + "/" + proto, portBinding{parts[0], parts[1]}, true
}

func (o Launch) parse() (map[string][]portBinding, []domain.Mount, error) {
	if len(o.Environment) > 512 || len(o.Ports) > 128 {
		return nil, nil, ErrUnsafe
	}
	ports := map[string][]portBinding{}
	seen := map[string]bool{}
	for _, line := range o.Ports {
		key, binding, ok := splitPort(line)
		if !ok {
			return nil, nil, ErrUnsafe
		}
		_, proto, _ := strings.Cut(key, "/")
		src := binding.HostPort + "/" + proto
		if seen[src] {
			return nil, nil, ErrUnsafe
		}
		seen[src] = true
		ports[key] = append(ports[key], binding)
	}
	var mounts []domain.Mount
	for _, line := range o.Volumes {
		fields := strings.Split(line, ":")
		if len(fields) != 3 || fields[2] != "ro" && fields[2] != "rw" {
			return nil, nil, ErrUnsafe
		}
		mounts = append(mounts, domain.Mount{Name: fields[0], Destination: fields[1], Writable: fields[2] == "rw"})
	}
	if !domain.ValidMounts(mounts) {
		return nil, nil, ErrUnsafe
	}
	slices.SortFunc(mounts, func(a, b domain.Mount) int { return strings.Compare(a.Destination, b.Destination) })
	keys := map[string]bool{}
	for _, line := range o.Environment {
		key, _, ok := strings.Cut(line, "=")
		if !ok || !envKey.MatchString(key) || keys[key] || strings.ContainsAny(line, "\x00\r\n") {
			return nil, nil, ErrUnsafe
		}
		keys[key] = true
	}
	return ports, mounts, nil
}

func (o Launch) Valid() bool { _, _, err := o.parse(); return err == nil }

// The revision covers the selected immutable image and actual local volumes.
// Environment values stay in the authenticated, encrypted operation payload.
func (c *Client) launchSpec(ctx context.Context, t Target, o Launch) (launchRequest, string, error) {
	var q launchRequest
	ports, mounts, err := o.parse()
	if err != nil || !t.valid() {
		return q, "", ErrUnsafe
	}
	img, err := c.InspectImage(ctx, t.Digest)
	if err != nil {
		return q, "", err
	}
	if len(img.Config.Entrypoint)+len(img.Config.Cmd) == 0 {
		return q, "", ErrUnsafe
	}
	for path := range img.Config.Volumes {
		if !slices.ContainsFunc(mounts, func(m domain.Mount) bool { return m.Destination == path }) {
			return q, "", ErrUnsafe
		}
	}
	q.Image, q.User, q.Env = t.Digest, t.RuntimeUser, o.Environment
	q.Labels = map[string]string{ownerKey: t.Operation, digestKey: t.Digest}
	q.ExposedPorts = map[string]struct{}{}
	for key := range ports {
		q.ExposedPorts[key] = struct{}{}
	}
	q.HostConfig = hostConfig{NetworkMode: "bridge", IpcMode: "private", CgroupnsMode: "private",
		CapDrop: []string{"ALL"}, SecurityOpt: []string{"no-new-privileges"}, PortBindings: ports}
	var volumes []volume
	for _, m := range mounts {
		var v volume
		if err = c.read(ctx, "/volumes/"+m.Name, &v); err != nil || !v.local() || v.Name != m.Name {
			return q, "", ErrConflict
		}
		volumes = append(volumes, v.normalized())
		q.HostConfig.Mounts = append(q.HostConfig.Mounts, mountRequest{Type: "volume", Source: m.Name, Target: m.Destination, ReadOnly: !m.Writable, VolumeOptions: &volumeOptions{NoCopy: true}})
	}
	return q, fingerprint([]any{t, volumes, mounts, ports, o.Start}), nil
}

func (c *Client) PreviewLaunch(ctx context.Context, t Target, o Launch) (string, error) {
	_, stamp, err := c.launchSpec(ctx, t, o)
	if err != nil {
		return "", err
	}
	if _, err = c.inspect(ctx, t.Name); err != ErrMissing {
		return "", ErrConflict
	}
	return stamp, nil
}

func (c *Client) Launch(ctx context.Context, t Target, o Launch, stamp string, lookup bool) (string, error) {
	q, current, err := c.launchSpec(ctx, t, o)
	if err != nil || stamp == "" || stamp != current {
		return "", ErrConflict
	}
	id := t.Name
	if !lookup {
		if _, err = c.inspect(ctx, t.Name); err != ErrMissing {
			return "", ErrConflict
		}
		var reply struct{ ID string }
		if err = c.change(ctx, "POST", "/containers/create?name="+url.QueryEscape(t.Name)+"&platform="+url.QueryEscape(c.host.Platform), q, &reply); err != nil {
			return "", err
		}
		if !domain.ContainerID.MatchString(reply.ID) {
			return "", ErrReply
		}
		id = reply.ID
	}
	verify := func(want string) (string, error) {
		x, err := c.inspect(ctx, id)
		if err != nil || x.Name != t.Name || x.Image != t.Digest || !owned(x, t.Operation, t.Digest) || !x.State.known() || x.State.Status != want ||
			t.RuntimeUser != "" && x.Config.User != t.RuntimeUser || x.HostConfig.Privileged || x.HostConfig.NetworkMode != "bridge" ||
			!maps.EqualFunc(x.HostConfig.PortBindings, q.HostConfig.PortBindings, slices.Equal[[]portBinding]) {
			return "", ErrConflict
		}
		for _, value := range o.Environment {
			if !slices.Contains(x.Config.Env, value) {
				return "", ErrConflict
			}
		}
		_, mounts, _ := o.parse()
		live, err := x.mounts()
		if err != nil || !slices.Equal(live, mounts) {
			return "", ErrConflict
		}
		if len(mounts) > 0 {
			if _, rev, err := c.launchSpec(ctx, t, o); err != nil || rev != stamp {
				return "", ErrConflict
			}
		}
		return x.ID, nil
	}
	if !o.Start {
		return verify("created")
	}
	if !lookup {
		if _, err = verify("created"); err != nil {
			return "", err
		}
		if err = c.change(ctx, "POST", "/containers/"+id+"/start", nil, nil); err != nil {
			return "", err
		}
	}
	return verify("running")
}
