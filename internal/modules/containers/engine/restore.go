package engine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

var operation = regexp.MustCompile("^[A-Z2-7]{26}$")
var ErrHealth = errors.New("container health not confirmed")

type Target struct {
	Operation, Name, Digest string
	RuntimeUser             string
}

func (t Target) valid() bool {
	return operation.MatchString(t.Operation) && domain.Name.MatchString(t.Name) && !domain.ContainerID.MatchString(t.Name) && domain.Digest(t.Digest)
}
func (t Target) volume(i int) string {
	return fmt.Sprintf("matrestra-%s-%d", strings.ToLower(t.Operation), i)
}

type Receipt struct {
	Container, Image, Configuration, Health string
	Mounts                                  []domain.Mount
}

type application struct {
	Target
	image, content string
	runtime        domain.Runtime
	mounts         []domain.Mount
	volumes        []domain.Volume
}

func (c *Client) application(data []byte, t Target) (application, domain.Bundle, error) {
	if !t.valid() {
		return application{}, domain.Bundle{}, ErrConflict
	}
	b, err := domain.Decode(data, t.Digest)
	if err != nil || b.Source == c.host.ID || b.Pin.Platform != c.host.Platform {
		return application{}, domain.Bundle{}, domain.ErrPackage
	}
	a := application{Target: t, image: b.Pin.ID, content: b.Pin.ID, runtime: b.Runtime, volumes: b.Volumes}
	for i, v := range b.Volumes {
		m := v.Mount
		m.Name = t.volume(i)
		a.mounts = append(a.mounts, m)
	}
	return a, b, nil
}

func (c *Client) free(ctx context.Context, a application) error {
	if _, err := c.inspect(ctx, a.Name); err != ErrMissing {
		return ErrConflict
	}
	for _, m := range a.mounts {
		var v volume
		if c.read(ctx, "/volumes/"+m.Name, &v) != ErrMissing {
			return ErrConflict
		}
	}
	return nil
}

// Check the whole package and all destination names before the first write.
func (c *Client) PreviewRestore(ctx context.Context, t Target, data []byte) (Receipt, error) {
	a, _, err := c.application(data, t)
	if err != nil {
		return Receipt{}, err
	}
	if err = c.free(ctx, a); err != nil {
		return Receipt{}, err
	}
	return Receipt{Image: a.image, Configuration: fingerprint(a.runtime), Mounts: a.mounts}, nil
}

func (c *Client) newVolume(ctx context.Context, a application, i int) error {
	name := a.mounts[i].Name
	// Docker's create may return an existing volume without a conflict.
	// An unpredictable per-attempt nonce distinguishes this response.
	const attempt = "io.matrestra.reservation"
	nonce := rand.Text()
	labels := map[string]string{ownerKey: a.Operation, digestKey: a.Digest, attempt: nonce}
	input := struct {
		Name, Driver string
		Labels       map[string]string
	}{name, "local", labels}
	var v volume
	if err := c.change(ctx, "POST", "/volumes/create", input, &v); err != nil {
		return err
	}
	if v.Name != name || !v.local() || !reflect.DeepEqual(v.Labels, labels) {
		return ErrConflict
	}
	all, err := c.scan(ctx)
	if err != nil || !reflect.DeepEqual(all.volumes[name], v.normalized()) || !all.exclusive(v, "") {
		return ErrConflict
	}
	copy, err := c.copyVolume(ctx, a.image, v, a.volumes[i].Tree)
	if err != nil {
		return err
	}
	if copy.Digest() != a.volumes[i].Digest {
		return domain.ErrVolume
	}
	return nil
}

func (a application) verify(all inventory, x container) error {
	if !owned(x, a.Operation, a.Digest) || x.Name != a.Name || x.Image != a.image || !x.isolated() ||
		!x.State.known() || fingerprint(x.runtime()) != fingerprint(a.runtime) {
		return ErrConflict
	}
	mounts, err := x.mounts()
	if err != nil || !reflect.DeepEqual(mounts, a.mounts) {
		return ErrConflict
	}
	for _, m := range mounts {
		v := all.volumes[m.Name]
		if !v.local() || v.Labels[ownerKey] != a.Operation || v.Labels[digestKey] != a.Digest || !all.exclusive(v, x.ID) {
			return ErrConflict
		}
		for _, b := range x.Mounts {
			if b.Name == m.Name && b.Source != v.Mountpoint {
				return ErrConflict
			}
		}
	}
	return nil
}

func (c *Client) verify(ctx context.Context, a application, id string) (container, error) {
	all, err := c.scan(ctx)
	if err != nil {
		return container{}, err
	}
	for _, x := range all.all {
		if x.Name == a.Name && (id == "" || x.ID == id) {
			return x, a.verify(all, x)
		}
	}
	return container{}, ErrMissing
}

func (c *Client) healthy(ctx context.Context, a application, id string) (Receipt, error) {
	check, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		x, err := c.inspect(check, a.Name)
		if err != nil {
			return Receipt{}, err
		}
		if id == "" {
			id = x.ID
		}
		if x.ID != id || !owned(x, a.Operation, a.Digest) || x.State.Status != "running" {
			return Receipt{}, ErrConflict
		}
		switch x.State.Health.Status {
		case "healthy":
			x, err = c.verify(check, a, id)
			if err != nil {
				return Receipt{}, err
			}
			if x.State.Status != "running" || x.State.Health.Status != "healthy" {
				return Receipt{}, ErrHealth
			}
			if _, err = c.InspectImage(check, x.Image); err != nil {
				return Receipt{}, err
			}
			return Receipt{Container: x.ID, Image: a.content, Configuration: fingerprint(x.runtime()), Health: x.State.Health.Status, Mounts: a.mounts}, nil
		case "starting":
		default:
			return Receipt{}, ErrHealth
		}
		select {
		case <-check.Done():
			return Receipt{}, ErrHealth
		case <-tick.C:
		}
	}
}

func (c *Client) start(ctx context.Context, a application) (Receipt, error) {
	id, err := c.create(ctx, a.Name, a.image, a.Operation, a.Digest, a.runtime, a.mounts)
	if err != nil {
		return Receipt{}, err
	}
	x, err := c.verify(ctx, a, id)
	if err != nil || x.State.Status != "created" {
		return Receipt{}, ErrConflict
	}
	if err = c.change(ctx, "POST", "/containers/"+id+"/start", nil, nil); err != nil {
		return Receipt{}, err
	}
	return c.healthy(ctx, a, id)
}

// Restore never writes to an existing volume. A crash after reserving even
// one volume requires reconciliation. No partial package is started.
func (c *Client) Restore(ctx context.Context, t Target, data []byte) (Receipt, error) {
	a, b, err := c.application(data, t)
	if err != nil {
		return Receipt{}, err
	}
	if err = c.free(ctx, a); err != nil {
		return Receipt{}, err
	}
	a.image, err = c.LocalID(ctx, b.Pin)
	if err == ErrMissing {
		if err = c.Import(ctx, b.Image, b.Pin); err != nil {
			return Receipt{}, fmt.Errorf("image import: %w", err)
		}
		a.image, err = c.LocalID(ctx, b.Pin)
	}
	if err != nil {
		return Receipt{}, err
	}
	for i := range a.volumes {
		if err = c.newVolume(ctx, a, i); err != nil {
			return Receipt{}, fmt.Errorf("volume %d: %w", i, err)
		}
	}
	// Re-read every volume after the final copy, before creating a writer.
	for i, m := range a.mounts {
		var v volume
		if c.read(ctx, "/volumes/"+m.Name, &v) != nil || v.Name != m.Name || v.Labels[ownerKey] != a.Operation || v.Labels[digestKey] != a.Digest {
			return Receipt{}, ErrConflict
		}
		copy, err := c.copyVolume(ctx, a.image, v, nil)
		if err != nil || copy.Digest() != a.volumes[i].Digest {
			return Receipt{}, domain.ErrVolume
		}
	}
	return c.start(ctx, a)
}

// Reconcile is strictly read-only. A healthy application may have already
// advanced its data, so never restore a second time to verify a lost reply.
func (c *Client) Reconcile(ctx context.Context, t Target, data []byte) (Receipt, error) {
	a, b, err := c.application(data, t)
	if err != nil {
		return Receipt{}, err
	}
	a.image, err = c.LocalID(ctx, b.Pin)
	if err != nil {
		return Receipt{}, err
	}
	return c.healthy(ctx, a, "")
}

func (c *Client) deployment(ctx context.Context, t Target) (application, error) {
	if !t.valid() {
		return application{}, ErrConflict
	}
	img, err := c.InspectImage(ctx, t.Digest)
	if err != nil {
		return application{}, err
	}
	r := img.Config.Runtime
	if t.RuntimeUser != "" {
		r.User = t.RuntimeUser
	}
	if len(r.Labels) == 0 {
		r.Labels = nil
	}
	if !r.Valid() || len(img.Config.Volumes) > 0 {
		return application{}, ErrUnsafe
	}
	return application{Target: t, image: t.Digest, content: t.Digest, runtime: r}, nil
}

func (c *Client) PreviewDeploy(ctx context.Context, t Target) (Receipt, error) {
	a, err := c.deployment(ctx, t)
	if err != nil {
		return Receipt{}, err
	}
	if err = c.free(ctx, a); err != nil {
		return Receipt{}, err
	}
	return Receipt{Image: a.image, Configuration: fingerprint(a.runtime)}, nil
}

func (c *Client) Deploy(ctx context.Context, t Target, lookup bool) (Receipt, error) {
	a, err := c.deployment(ctx, t)
	if err != nil {
		return Receipt{}, err
	}
	if lookup {
		return c.healthy(ctx, a, "")
	}
	if err = c.free(ctx, a); err != nil {
		return Receipt{}, err
	}
	return c.start(ctx, a)
}
