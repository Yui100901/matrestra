package engine

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// RecreatePlan carries IDs and fingerprints only. Configuration is re-read
// inside the authenticated connection, never serialized into a receipt.
type RecreatePlan struct {
	Operation, Name, Original, OriginalImage, Backup, Candidate, CandidateName, Image, RuntimeUser string
	Configuration, Generation, Replacement                                                         string
	Running                                                                                        bool
}

var ErrRestored = errors.New("recreation failed and original container restored")

type replacement struct {
	domain.Runtime
	Image          string
	Tty, OpenStdin bool
	ExposedPorts   map[string]struct{}
	HostConfig     hostConfig
}

func generation(x container) string {
	return fingerprint([]any{x.ID, x.Image, x.Config, x.HostConfig, x.Mounts, x.State.Status, x.State.StartedAt, x.State.FinishedAt, x.RestartCount})
}

func profile(x container) string {
	return fingerprint([]any{x.Config, x.HostConfig, x.Mounts})
}

func (c *Client) replacement(ctx context.Context, x container, p RecreatePlan) (replacement, error) {
	var q replacement
	if x.ID != p.Original || x.Name != p.Name || x.Image != p.OriginalImage || x.recreationBlock() != "" ||
		p.RuntimeUser != "" && x.Config.User != p.RuntimeUser || len(x.Config.Cmd)+len(x.Config.Entrypoint) == 0 {
		return q, ErrUnsafe
	}
	img, err := c.InspectImage(ctx, p.Image)
	if err != nil {
		return q, err
	}
	mounts, err := x.mounts()
	if err != nil {
		return q, err
	}
	for path := range img.Config.Volumes {
		if !slices.ContainsFunc(mounts, func(m domain.Mount) bool { return m.Destination == path }) {
			return q, ErrUnsafe
		}
	}
	for _, m := range x.Mounts {
		var v volume
		if c.read(ctx, "/volumes/"+m.Name, &v) != nil || v.Name != m.Name || !v.local() || v.Mountpoint != m.Source {
			return q, ErrUnsafe
		}
	}
	q = replacement{Runtime: x.runtime(), Image: p.Image, Tty: x.Config.Tty, OpenStdin: x.Config.OpenStdin,
		ExposedPorts: x.Config.ExposedPorts, HostConfig: x.HostConfig}
	if q.Labels == nil {
		q.Labels = map[string]string{}
	}
	q.Labels[ownerKey], q.Labels[digestKey] = p.Operation, p.Image
	// Rebuild the mount requests from the resolved, checked local volumes.
	// Never let a new image initialize or replace an existing volume.
	q.HostConfig.Mounts = nil
	for _, m := range mounts {
		q.HostConfig.Mounts = append(q.HostConfig.Mounts, mountRequest{Type: "volume", Source: m.Name, Target: m.Destination,
			ReadOnly: !m.Writable, VolumeOptions: &volumeOptions{NoCopy: true}})
	}
	return q, nil
}

func (c *Client) PlanRecreation(ctx context.Context, op, id, image, user string) (RecreatePlan, api.ContainerRecreation, []domain.Mount, error) {
	var p RecreatePlan
	var v api.ContainerRecreation
	if !domain.ContainerID.MatchString(id) || !domain.Digest(image) || !domain.Name.MatchString(op) {
		return p, v, nil, ErrUnsafe
	}
	x, err := c.inspect(ctx, id)
	if err != nil {
		return p, v, nil, err
	}
	p = RecreatePlan{Operation: op, Original: id, OriginalImage: x.Image, Name: x.Name, Running: x.State.Status == "running",
		Backup: "matrestra-old-" + strings.ToLower(op), CandidateName: "matrestra-next-" + strings.ToLower(op),
		Image: image, RuntimeUser: user, Configuration: profile(x), Generation: generation(x)}
	if _, err = c.replacement(ctx, x, p); err != nil {
		return p, v, nil, err
	}
	if !c.available(ctx, p.Backup) || !c.available(ctx, p.CandidateName) {
		return p, v, nil, ErrConflict
	}
	cfg := x.metadata()
	v = api.ContainerRecreation{Original: id, PreviousImage: x.Image, BackupName: p.Backup, CandidateName: p.CandidateName,
		Running: p.Running, Ports: cfg.PortBindings, Networks: cfg.Networks}
	mounts, err := x.mounts()
	return p, v, mounts, err
}

func (c *Client) available(ctx context.Context, name string) bool {
	_, err := c.inspect(ctx, name)
	return err == ErrMissing
}

func (c *Client) rename(ctx context.Context, id, name string) error {
	if !domain.Name.MatchString(name) || !domain.ContainerID.MatchString(id) || !c.available(ctx, name) {
		return ErrConflict
	}
	if err := c.change(ctx, "POST", "/containers/"+id+"/rename?name="+url.QueryEscape(name), nil, nil); err != nil {
		return err
	}
	x, err := c.inspect(ctx, id)
	if err != nil || x.Name != name {
		return ErrConflict
	}
	return nil
}

func (c *Client) ensureStopped(ctx context.Context, x container) error {
	if !x.State.known() {
		return ErrUnsafe
	}
	if x.State.Status != "running" {
		return nil
	}
	proc, err := c.PlanControl(ctx, x.ID, "stop")
	if err != nil || proc.StartedAt != x.State.StartedAt || proc.Name != x.Name || proc.Image != x.Image {
		return ErrConflict
	}
	_, err = c.Control(ctx, proc, "stop")
	return err
}

func (c *Client) ensureStarted(ctx context.Context, x container) error {
	proc, err := c.PlanControl(ctx, x.ID, "start")
	if err != nil || proc.Name != x.Name || proc.Image != x.Image {
		return ErrConflict
	}
	if _, err = c.Control(ctx, proc, "start"); err != nil {
		return err
	}
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	for {
		select {
		case <-wait.Done():
			return ErrReply
		case <-time.After(time.Second):
		}
		live, err := c.inspect(wait, x.ID)
		if err != nil || live.Name != x.Name || live.Image != x.Image || !live.State.known() || live.State.Status != "running" || live.RestartCount != x.RestartCount {
			return ErrReply
		}
		if !x.metadata().Healthcheck || live.State.Health.Status == "healthy" {
			return nil
		}
		if live.State.Health.Status != "starting" {
			return ErrReply
		}
	}
}

func verifiedCandidate(x, y container, p RecreatePlan) bool {
	mounts, e1 := x.mounts()
	mounted, e2 := y.mounts()
	if e1 != nil || e2 != nil || !slices.Equal(mounts, mounted) || y.Image != p.Image || !owned(y, p.Operation, p.Image) ||
		y.Name != p.CandidateName || !y.State.known() || y.State.Status != "created" || y.HostConfig.Privileged || y.HostConfig.AutoRemove ||
		y.HostConfig.NetworkMode != x.HostConfig.NetworkMode || y.HostConfig.ReadonlyRootfs != x.HostConfig.ReadonlyRootfs ||
		y.Config.User != x.Config.User || !maps.EqualFunc(x.HostConfig.PortBindings, y.HostConfig.PortBindings, slices.Equal[[]portBinding]) {
		return false
	}
	for _, v := range x.Config.Env {
		if !slices.Contains(y.Config.Env, v) {
			return false
		}
	}
	return true
}

// Create and check a stopped candidate before interrupting the old service.
// Neither container, image nor volume is ever deleted in a switch or rollback.
func (c *Client) Recreate(ctx context.Context, p *RecreatePlan) error {
	x, err := c.inspect(ctx, p.Original)
	if err != nil || generation(x) != p.Generation || profile(x) != p.Configuration || p.Candidate != "" ||
		!c.available(ctx, p.Backup) || !c.available(ctx, p.CandidateName) {
		return ErrProcessChanged
	}
	q, err := c.replacement(ctx, x, *p)
	if err != nil {
		return ErrProcessChanged
	}
	var reply struct{ ID string }
	if err = c.change(ctx, "POST", "/containers/create?name="+url.QueryEscape(p.CandidateName)+"&platform="+url.QueryEscape(c.host.Platform), q, &reply); err != nil {
		return err
	}
	if !domain.ContainerID.MatchString(reply.ID) || reply.ID == x.ID {
		return ErrReply
	}
	y, err := c.inspect(ctx, reply.ID)
	if err != nil || !verifiedCandidate(x, y, *p) {
		return ErrConflict
	}
	p.Candidate = reply.ID
	latest, err := c.inspect(ctx, x.ID)
	if err != nil || latest.Name != p.Name || generation(latest) != p.Generation {
		return ErrConflict
	}
	if err = c.switchTo(ctx, *p, x, y); err != nil {
		if c.restoreOriginal(ctx, *p) == nil {
			return ErrRestored
		}
		return ErrReply
	}
	return nil
}

func (c *Client) switchTo(ctx context.Context, p RecreatePlan, x, y container) error {
	if err := c.ensureStopped(ctx, x); err != nil {
		return err
	}
	if err := c.rename(ctx, x.ID, p.Backup); err != nil {
		return err
	}
	if err := c.rename(ctx, y.ID, p.Name); err != nil {
		return err
	}
	y.Name = p.Name
	if p.Running {
		if err := c.ensureStarted(ctx, y); err != nil {
			return err
		}
	}
	_, err := c.PlanRecovery(ctx, p)
	return err
}

// A recovery preview pins BOTH live IDs and process generations. A replaced
// candidate, released backup name, or intervening restart invalidates it.
func (c *Client) PlanRecovery(ctx context.Context, p RecreatePlan) (string, error) {
	x, err := c.inspect(ctx, p.Original)
	if err != nil || x.Name != p.Backup || x.Image != p.OriginalImage || profile(x) != p.Configuration ||
		!x.State.known() || x.State.Status != "exited" {
		return "", ErrConflict
	}
	y, err := c.inspect(ctx, p.Candidate)
	if err != nil || !owned(y, p.Operation, p.Image) || y.Name != p.Name || y.Image != p.Image ||
		!y.State.known() || !c.available(ctx, p.CandidateName) {
		return "", ErrConflict
	}
	return fingerprint([]any{generation(x), generation(y)}), nil
}

func (c *Client) Recover(ctx context.Context, p RecreatePlan) error {
	stamp, err := c.PlanRecovery(ctx, p)
	if err != nil || stamp != p.Replacement {
		return ErrProcessChanged
	}
	return c.restoreOriginal(ctx, p)
}

func (c *Client) restoreOriginal(ctx context.Context, p RecreatePlan) error {
	x, err := c.inspect(ctx, p.Original)
	if err != nil || x.Image != p.OriginalImage || x.Name != p.Backup && x.Name != p.Name || profile(x) != p.Configuration || !x.State.known() {
		return ErrConflict
	}
	y, err := c.inspect(ctx, p.Candidate)
	if err != nil || y.Image != p.Image || y.Name != p.Name && y.Name != p.CandidateName || !owned(y, p.Operation, p.Image) {
		return ErrConflict
	}
	if err = c.ensureStopped(ctx, y); err != nil {
		return err
	}
	if y.Name != p.CandidateName {
		if err = c.rename(ctx, y.ID, p.CandidateName); err != nil {
			return err
		}
	}
	if x.Name != p.Name {
		if err = c.rename(ctx, x.ID, p.Name); err != nil {
			return err
		}
		x.Name = p.Name
	}
	if p.Running && x.State.Status != "running" {
		if err = c.ensureStarted(ctx, x); err != nil {
			return err
		}
	}
	live, err := c.inspect(ctx, p.Original)
	if err != nil || live.Name != p.Name || live.Image != p.OriginalImage || !live.State.known() ||
		(live.State.Status == "running") != p.Running || profile(live) != p.Configuration {
		return ErrReply
	}
	return c.check(ctx)
}
