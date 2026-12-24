package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"maps"
	"net/url"
	"reflect"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

const (
	ownerKey  = "io.matrestra.operation"
	digestKey = "io.matrestra.package"
)

var ErrConflict = errors.New("container or volume conflicts with operation")

type createRequest struct {
	domain.Runtime
	Image      string
	HostConfig struct {
		ReadonlyRootfs                     bool
		NetworkMode, CgroupnsMode, IpcMode string
		CapDrop, SecurityOpt               []string
		Mounts                             []mountRequest
	}
}

func (c *Client) create(ctx context.Context, name, image, owner, digest string, r domain.Runtime, mounts []domain.Mount) (string, error) {
	if !domain.Name.MatchString(name) || !domain.Digest(image) || !domain.ValidMounts(mounts) || owner == "" || !domain.Digest(digest) {
		return "", ErrUnsafe
	}
	in := createRequest{Runtime: r, Image: image}
	in.Labels = maps.Clone(r.Labels)
	if in.Labels == nil {
		in.Labels = map[string]string{}
	}
	in.Labels[ownerKey] = owner
	in.Labels[digestKey] = digest
	in.HostConfig.NetworkMode = "none"
	in.HostConfig.CgroupnsMode = "private"
	in.HostConfig.IpcMode = "private"
	in.HostConfig.ReadonlyRootfs = true
	in.HostConfig.CapDrop = []string{"ALL"}
	in.HostConfig.SecurityOpt = []string{"no-new-privileges"}
	for _, m := range mounts {
		in.HostConfig.Mounts = append(in.HostConfig.Mounts, mountRequest{Type: "volume", Source: m.Name, Target: m.Destination,
			ReadOnly: !m.Writable, VolumeOptions: &volumeOptions{NoCopy: true}})
	}
	var reply struct {
		ID       string
		Warnings []string
	}
	if err := c.change(ctx, "POST", "/containers/create?name="+url.QueryEscape(name)+"&platform="+url.QueryEscape(c.host.Platform), in, &reply); err != nil {
		return "", err
	}
	if !domain.ContainerID.MatchString(reply.ID) {
		return "", ErrReply
	}
	return reply.ID, nil
}

func owned(x container, owner, digest string) bool {
	return x.Config.Labels[ownerKey] == owner && x.Config.Labels[digestKey] == digest
}

// A stopped, one-use helper with volume-nocopy avoids executing anything
// from the image and prevents Docker from seeding a volume from the image.
// The only DELETE in this adapter is for the exact helper we just created.
func (c *Client) copyVolume(ctx context.Context, image string, expected volume, write domain.Tree) (tree domain.Tree, err error) {
	name := expected.Name
	if !domain.Name.MatchString(name) {
		return nil, ErrUnsafe
	}
	var v volume
	if c.read(ctx, "/volumes/"+name, &v) != nil || !reflect.DeepEqual(v.normalized(), expected.normalized()) || !v.local() {
		return nil, ErrUnsafe
	}
	owner := rand.Text()
	token := fingerprint(v)
	mount := domain.Mount{Name: name, Destination: domain.Payload, Writable: write != nil}
	id, err := c.create(ctx, "matrestra-copy-"+strings.ToLower(owner), image, owner, token, domain.Runtime{Entrypoint: []string{"/inert"}}, []domain.Mount{mount})
	if err != nil {
		return nil, err
	}
	x, err := c.inspect(ctx, id)
	if err != nil || !owned(x, owner, token) || x.ID != id || !x.State.known() || x.State.Status != "created" {
		return nil, ErrConflict
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if c.change(cleanup, "DELETE", "/containers/"+id, nil, nil) != nil {
			tree = nil
			err = ErrReply
		}
	}()
	mounts, e := x.mounts()
	if e != nil || x.Image != image || !x.isolated() || len(mounts) != 1 || mounts[0] != mount || x.Mounts[0].Source != v.Mountpoint {
		return nil, ErrConflict
	}
	v = volume{}
	if c.read(ctx, "/volumes/"+name, &v) != nil || !reflect.DeepEqual(v.normalized(), expected.normalized()) {
		return nil, ErrConflict
	}
	route := "/containers/" + id + "/archive?path=" + url.QueryEscape(domain.Payload)
	read := func() (domain.Tree, error) {
		b, err := c.request(ctx, "GET", route, "", nil, domain.MaxTar)
		if err != nil {
			return nil, err
		}
		return domain.ReadVolume(b)
	}
	if write != nil {
		// Only a newly reserved, empty volume is ever writable. Existing
		// volumes are inspected by the caller using a read-only helper.
		empty, err := read()
		if err != nil || len(empty) != 1 {
			return nil, ErrConflict
		}
		b, err := write.Archive()
		if err != nil {
			return nil, err
		}
		if _, err = c.request(ctx, "PUT", route+"&copyUIDGID=1&noOverwriteDirNonDir=1", "application/x-tar", b, 4096); err != nil {
			return nil, err
		}
	}
	return read()
}
