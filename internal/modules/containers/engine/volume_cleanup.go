package engine

import (
	"context"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Reject incomplete inventory and any mount or named volume still associated
// with a container (including stopped instances) or a retained restore.
func (c *Client) PlanVolume(ctx context.Context, name string) (string, error) {
	if !domain.Name.MatchString(name) || strings.HasPrefix(name, "matrestra-") {
		return "", ErrUnsafe
	}
	all, err := c.scan(ctx)
	if err != nil {
		return "", err
	}
	v, ok := all.volumes[name]
	if !ok || !v.local() || len(v.Labels) > 0 {
		return "", ErrUnsafe
	}
	for _, x := range all.all {
		for _, m := range x.Mounts {
			if related(m, v) {
				return "", ErrUnsafe
			}
		}
	}
	return fingerprint(v.normalized()), nil
}
func (c *Client) RemoveVolume(ctx context.Context, name, stamp string) error {
	current, err := c.PlanVolume(ctx, name)
	if err != nil || current != stamp {
		return ErrImageChanged
	}
	if err = c.change(ctx, "DELETE", "/volumes/"+name+"?force=false", nil, nil); err != nil {
		return err
	}
	var v volume
	if c.read(ctx, "/volumes/"+name, &v) != ErrMissing {
		return ErrConflict
	}
	return nil
}
