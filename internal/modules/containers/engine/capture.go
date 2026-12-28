package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

type Preview struct {
	ID, Name, Image, Platform, Configuration string
	Running                                  bool
	Started, Finished                        string
	Mounts                                   []domain.Mount
	VolumeIdentity                           []string
}

func fingerprint(v any) string { b, _ := json.Marshal(v); return domain.Sum(b) }

func (x container) runtime() domain.Runtime {
	r := x.Config.Runtime
	r.Labels = maps.Clone(r.Labels)
	delete(r.Labels, ownerKey)
	delete(r.Labels, digestKey)
	if len(r.Labels) == 0 {
		r.Labels = nil
	}
	return r
}

// Only the profile we can reproduce is eligible. In particular, a writable
// container layer, external device, nested mount or implicit anonymous
// volume would leave data or security-sensitive configuration behind.
func (x container) isolated() bool {
	h := x.HostConfig
	return h.NetworkMode == "none" && h.PidMode == "" && h.UTSMode == "" && h.UsernsMode == "" &&
		(h.IpcMode == "private" || h.IpcMode == "") && h.CgroupnsMode != "host" && !h.Privileged && !h.AutoRemove &&
		h.ReadonlyRootfs && len(h.CapAdd) == 0 && len(h.CapDrop) == 1 && strings.EqualFold(h.CapDrop[0], "ALL") &&
		len(h.SecurityOpt) == 1 && (h.SecurityOpt[0] == "no-new-privileges" || h.SecurityOpt[0] == "no-new-privileges=true" || h.SecurityOpt[0] == "no-new-privileges:true") &&
		len(h.VolumesFrom)+len(h.GroupAdd)+len(h.Devices)+len(h.DeviceRequests)+len(h.DeviceCgroupRules)+len(h.Tmpfs) == 0 &&
		h.Memory == 0 && h.NanoCpus == 0 && h.CPUQuota == 0 && h.CPUShares == 0 && h.CpusetCpus == "" && h.PidsLimit == nil &&
		(h.RestartPolicy.Name == "no" || h.RestartPolicy.Name == "") && !x.Config.Tty && !x.Config.OpenStdin &&
		len(x.Config.Volumes) == 0 && len(x.Mounts) == len(h.Mounts)
}

// Docker CLI 28 initializes DriverConfig to {} even when the user only
// requests volume-nocopy. Check its meaning and the actual volume driver.
func (o *volumeOptions) local() bool {
	if o == nil {
		return true
	}
	if o.Subpath != "" {
		return false
	}
	if len(o.DriverConfig) == 0 {
		return true
	}
	var d struct {
		Name    string
		Options map[string]string
	}
	dec := json.NewDecoder(bytes.NewReader(o.DriverConfig))
	dec.DisallowUnknownFields()
	return dec.Decode(&d) == nil && (d.Name == "" || d.Name == "local") && len(d.Options) == 0
}

func (x container) mounts() ([]domain.Mount, error) {
	var mounts []domain.Mount
	for _, m := range x.Mounts {
		if m.Type != "volume" || m.Driver != "local" || m.RW == nil {
			return nil, ErrUnsafe
		}
		found := slices.ContainsFunc(x.HostConfig.Mounts, func(r mountRequest) bool {
			return r.Type == "volume" && r.Source == m.Name && r.Target == m.Destination && r.ReadOnly != *m.RW &&
				r.VolumeOptions.local()
		})
		if !found {
			return nil, ErrUnsafe
		}
		mounts = append(mounts, domain.Mount{Name: m.Name, Destination: m.Destination, Writable: *m.RW})
	}
	slices.SortFunc(mounts, func(a, b domain.Mount) int { return strings.Compare(a.Destination, b.Destination) })
	if !domain.ValidMounts(mounts) {
		return nil, ErrUnsafe
	}
	return mounts, nil
}

func related(m mounted, v volume) bool {
	if m.Name == v.Name {
		return true
	}
	if m.Source == "" || v.Mountpoint == "" {
		return m.Type != "tmpfs"
	}
	a, b := path.Clean(m.Source), path.Clean(v.Mountpoint)
	return a == b || a == "/" || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// Scan the entire daemon including exited, paused, restarting and foreign
// containers. A known read-only peer is harmless. Unknown access is unsafe.
func (v inventory) exclusive(vol volume, except string) bool {
	for _, x := range v.all {
		if x.ID == except {
			continue
		}
		for _, m := range x.Mounts {
			if !related(m, vol) {
				continue
			}
			if m.RW == nil {
				return false
			}
			if !*m.RW {
				continue
			}
			if !x.State.known() || x.State.Status == "running" || x.HostConfig.RestartPolicy.Name != "no" && x.HostConfig.RestartPolicy.Name != "" {
				return false
			}
		}
	}
	return true
}

func (v inventory) preview(id, platform string) (Preview, domain.Runtime, error) {
	for _, x := range v.all {
		if x.ID != id {
			continue
		}
		r := x.runtime()
		mounts, err := x.mounts()
		s := x.State
		switch {
		case err != nil:
			return Preview{}, domain.Runtime{}, fmt.Errorf("%w: mount configuration", ErrUnsafe)
		case !x.isolated():
			return Preview{}, domain.Runtime{}, fmt.Errorf("%w: isolation profile", ErrUnsafe)
		case !r.Valid():
			return Preview{}, domain.Runtime{}, fmt.Errorf("%w: runtime configuration", ErrUnsafe)
		case !s.known() || s.Status == "created" ||
			(s.Status == "exited" && (*s.ExitCode != 0 || *s.OOMKilled)):
			return Preview{}, domain.Runtime{}, fmt.Errorf("%w: source state", ErrUnsafe)
		}
		p := Preview{ID: id, Name: x.Name, Image: x.Image, Platform: platform, Configuration: fingerprint(r), Running: s.Status == "running", Started: s.StartedAt, Finished: s.FinishedAt, Mounts: mounts}
		for _, m := range mounts {
			vol := v.volumes[m.Name]
			if !vol.local() {
				return Preview{}, domain.Runtime{}, fmt.Errorf("%w: volume type", ErrUnsafe)
			}
			if !v.exclusive(vol, x.ID) {
				return Preview{}, domain.Runtime{}, ErrUnsafe
			}
			for _, a := range x.Mounts {
				if a.Name == vol.Name && a.Source != vol.Mountpoint {
					return Preview{}, domain.Runtime{}, fmt.Errorf("%w: mount origin", ErrUnsafe)
				}
			}
			p.VolumeIdentity = append(p.VolumeIdentity, fingerprint(vol))
		}
		return p, r, nil
	}
	return Preview{}, domain.Runtime{}, ErrMissing
}

func (c *Client) Preview(ctx context.Context, id string) (Preview, error) {
	v, err := c.scan(ctx)
	if err != nil {
		return Preview{}, err
	}
	p, _, err := v.preview(id, c.host.Platform)
	if err != nil {
		return Preview{}, err
	}
	info, err := c.InspectImage(ctx, p.Image)
	if err != nil || len(info.Config.Volumes) != 0 {
		return Preview{}, ErrUnsafe
	}
	return p, nil
}

func (c *Client) clock(ctx context.Context) (time.Time, error) {
	var v struct{ ID, SystemTime string }
	if c.read(ctx, "/info", &v) != nil || v.ID != c.host.ID {
		return time.Time{}, ErrEndpoint
	}
	t, err := time.Parse(time.RFC3339Nano, v.SystemTime)
	if err != nil || t.IsZero() {
		return time.Time{}, ErrUnsafe
	}
	return t, nil
}

// Engine 28 may publish a die notification after stop returned. It is
// attributable only if both complete inventories agree on the exact
// stopped instance, including its start and finish time.
func stableExits(before, after inventory) map[string]bool {
	exited := map[string]state{}
	for _, x := range before.all {
		if x.State.Status == "exited" && x.State.known() {
			exited[x.ID] = x.State
		}
	}
	stable := map[string]bool{}
	for _, x := range after.all {
		if old, ok := exited[x.ID]; ok && x.State.Status == "exited" && x.State.known() && old.StartedAt == x.State.StartedAt && old.FinishedAt == x.State.FinishedAt {
			stable[x.ID] = true
		}
	}
	return stable
}

// A transient writer could start and exit between two identical snapshots.
// Use daemon time and fail closed if the event ring could have wrapped.
func (c *Client) quiet(ctx context.Context, begin time.Time, exited map[string]bool) error {
	end, err := c.clock(ctx)
	if err != nil || !end.After(begin) {
		return ErrUnsafe
	}
	stamp := func(t time.Time) string { return fmt.Sprintf("%d.%09d", t.Unix(), t.Nanosecond()) }
	data, err := c.request(ctx, "GET", "/events?since="+stamp(begin)+"&until="+stamp(end), "", nil, 2<<20)
	if err != nil {
		return ErrUnsafe
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	for i := 0; ; i++ {
		if i >= 256 {
			return ErrUnsafe
		}
		var e struct {
			Type, Action string
			Actor        struct{ ID string }
		}
		err := dec.Decode(&e)
		if err == io.EOF {
			return nil
		}
		if err != nil || e.Type == "" || e.Action == "" {
			return ErrUnsafe
		}
		if e.Type == "container" && e.Action == "die" && exited[e.Actor.ID] {
			continue
		}
		if e.Type == "container" && slices.Contains([]string{"start", "unpause", "restart", "die", "kill"}, e.Action) ||
			e.Type == "volume" && slices.Contains([]string{"create", "destroy"}, e.Action) {
			return fmt.Errorf("%w: %s", ErrUnsafe, e.Action)
		}
	}
}

// A successful stop acknowledges the container, but Docker may still
// publish its old running state in /containers/json. Wait only for the
// exact container we stopped. A missing or unexpected state, a failed read,
// or any mismatch in the subsequent full scan is still a hard failure.
func (c *Client) waitStoppedListing(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	for {
		states, err := c.ids(ctx)
		if err != nil {
			return err
		}
		switch states[id] {
		case "exited":
			return nil
		case "running":
		default:
			return ErrUnsafe
		}
		select {
		case <-ctx.Done():
			return ErrUnsafe
		case <-time.After(40 * time.Millisecond):
		}
	}
}

func (c *Client) Capture(ctx context.Context, expected Preview) (domain.Bundle, error) {
	now, err := c.Preview(ctx, expected.ID)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("preflight: %w", err)
	}
	if !reflect.DeepEqual(now, expected) {
		return domain.Bundle{}, fmt.Errorf("%w: source changed preflight", ErrUnsafe)
	}
	img, err := c.downloadImage(ctx, now.Image, true)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("image export: %w", err)
	}
	// Export the immutable image before downtime, then recheck every writer.
	live, err := c.Preview(ctx, expected.ID)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("during image export: %w", err)
	}
	if !reflect.DeepEqual(live, expected) {
		return domain.Bundle{}, fmt.Errorf("%w: source changed during image export", ErrUnsafe)
	}
	if now.Running {
		if err = c.change(ctx, "POST", "/containers/"+now.ID+"/stop?t=15", nil, nil); err != nil {
			return domain.Bundle{}, err
		}
	}
	begin, err := c.clock(ctx)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("capture clock: %w", err)
	}
	// Begin event monitoring before waiting so even a temporary writer in
	// the interval is accounted for by quiet.
	if now.Running {
		if err := c.waitStoppedListing(ctx, now.ID); err != nil {
			return domain.Bundle{}, fmt.Errorf("stop listing: %w", err)
		}
	}
	v, err := c.scan(ctx)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("inventory after stop: %w", err)
	}
	stopped, r, err := v.preview(now.ID, c.host.Platform)
	if now.Running {
		now.Running = false
		now.Finished = stopped.Finished
	}
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("after stop: %w", err)
	}
	if !reflect.DeepEqual(stopped, now) {
		return domain.Bundle{}, fmt.Errorf("%w: source changed after stop", ErrUnsafe)
	}
	out := domain.Bundle{Version: 1, Source: c.host.ID, Container: now.ID, Runtime: r, Pin: img.Pin(c.host.Platform), Image: img}
	var total, count int
	for _, m := range now.Mounts {
		tree, err := c.copyVolume(ctx, now.Image, v.volumes[m.Name], nil)
		if err != nil {
			return domain.Bundle{}, fmt.Errorf("volume transfer: %w", err)
		}
		n, err := tree.Check()
		total += n
		count += len(tree)
		if err != nil || total > domain.MaxVolume || count > domain.MaxEntries {
			return domain.Bundle{}, domain.ErrVolume
		}
		out.Volumes = append(out.Volumes, domain.Volume{Mount: m, Tree: tree, Digest: tree.Digest()})
	}
	final, err := c.scan(ctx)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("inventory after copy: %w", err)
	}
	after, _, err := final.preview(now.ID, c.host.Platform)
	if err != nil {
		return domain.Bundle{}, fmt.Errorf("final inventory: %w", err)
	}
	if !reflect.DeepEqual(stopped, after) {
		return domain.Bundle{}, fmt.Errorf("%w: source changed during copy", ErrUnsafe)
	}
	if err = c.quiet(ctx, begin, stableExits(v, final)); err != nil {
		return domain.Bundle{}, fmt.Errorf("event history: %w", err)
	}
	if err = out.Validate(); err != nil {
		return domain.Bundle{}, err
	}
	return out, nil
}
