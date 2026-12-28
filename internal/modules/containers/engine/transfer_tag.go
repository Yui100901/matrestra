package engine

import (
	"context"
	"net/url"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// TransferTag resolves through Docker to account for repository aliases. A
// replacement may not take a tag from an image used by any stopped or live
// container. An unreadable image is never treated as an absent tag.
func (c *Client) TransferTag(ctx context.Context, tag string, pin domain.Pin) (string, error) {
	if !domain.Digest(pin.ID) || !domain.Digest(pin.Manifest) || pin.Platform != c.host.Platform {
		return "", ErrUnsafe
	}
	info, err := c.imageByTag(ctx, tag)
	if err == ErrMissing {
		return "", nil
	}
	if err != nil || !domain.Digest(info.ID) {
		return "", ErrUnsafe
	}
	if info.ID == pin.ID || info.ID == pin.Manifest {
		return info.ID, nil
	}
	var users []struct{ ImageID string }
	if c.read(ctx, "/containers/json?all=1", &users) != nil || users == nil {
		return "", ErrUnsafe
	}
	for _, item := range users {
		if !domain.Digest(item.ImageID) || item.ImageID == info.ID {
			return "", ErrUnsafe
		}
	}
	return info.ID, nil
}

// MoveTransferTag may replace only the observed tag. It never deletes an
// image or requests a force operation. Recheck after the authorization guard.
func (c *Client) MoveTransferTag(ctx context.Context, tag, previous string, pin domain.Pin) error {
	if !ValidImageTag(tag) || previous != "" && !domain.Digest(previous) {
		return ErrImageChanged
	}
	id, err := c.LocalID(ctx, pin)
	if err != nil {
		return ErrImageChanged
	}
	checked := *c
	checked.guard = func(ctx context.Context) error {
		if err := c.guard(ctx); err != nil {
			return err
		}
		live, err := c.TransferTag(ctx, tag, pin)
		if err != nil || live != previous {
			return ErrImageChanged
		}
		return nil
	}
	i := strings.LastIndexByte(tag, ':')
	query := url.Values{"repo": {tag[:i]}, "tag": {tag[i+1:]}}
	if err := checked.change(ctx, "POST", "/images/"+id+"/tag?"+query.Encode(), nil, nil); err != nil {
		return err
	}
	info, err := c.imageByTag(ctx, tag)
	if err != nil || info.ID != id {
		return ErrReply
	}
	return nil
}
