package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// Only an explicit, local repository:tag is accepted. Neither this parser
// nor the tag operation opens a connection to the named registry.
var imageRef = regexp.MustCompile(`^(?:[a-z0-9][a-z0-9.-]*:[0-9]{1,5}/)?[a-z0-9]+(?:(?:[._/]|__|-+)[a-z0-9]+)*:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}$`)

func ValidImageTag(value string) bool {
	if !imageRef.MatchString(value) || domain.Digest(value) {
		return false
	}
	repo := value[:strings.LastIndexByte(value, ':')]
	if len(repo) > 255 {
		return false
	}
	if host, _, ok := strings.Cut(repo, "/"); ok {
		if _, p, ok := strings.Cut(host, ":"); ok && !port(p) {
			return false
		}
	}
	return true
}

type ImageMutation struct {
	ID, Action, Tag, Previous, Generation string
}

var ErrImageChanged = errors.New("image or tag changed before dispatch")

// Use Docker's own canonical name lookup so aliases like alpine:3 and
// docker.io/library/alpine:3 cannot silently replace one another.
func (c *Client) imageByTag(ctx context.Context, tag string) (ImageInfo, error) {
	var info ImageInfo
	if !ValidImageTag(tag) {
		return info, ErrUnsafe
	}
	err := c.read(ctx, "/images/"+tag+"/json", &info)
	return info, err
}

func (c *Client) PlanImage(ctx context.Context, id, action, tag string) (ImageMutation, error) {
	var zero ImageMutation
	info, err := c.InspectImage(ctx, id)
	if err != nil {
		return zero, err
	}
	plan := ImageMutation{ID: id, Action: action, Tag: tag}
	slices.Sort(info.RepoTags)
	slices.Sort(info.RepoDigests)
	switch action {
	case "tag":
		if _, err := c.imageByTag(ctx, tag); err != ErrMissing {
			return zero, ErrUnsafe
		}
	case "untag":
		if !slices.Contains(info.RepoTags, tag) {
			return zero, ErrUnsafe
		}
		for _, sibling := range info.RepoTags {
			if sibling != tag && ValidImageTag(sibling) {
				plan.Previous = sibling
				break
			}
		}
		if plan.Previous == "" {
			return zero, ErrUnsafe
		}
		selected, err := c.imageByTag(ctx, tag)
		if err != nil || selected.ID != id {
			return zero, ErrUnsafe
		}
		slices.Sort(selected.RepoTags)
		if !slices.Equal(info.RepoTags, selected.RepoTags) {
			return zero, ErrUnsafe
		}
	case "remove":
		// Reject multi-tag images instead of falling back to --force.
		if tag != "" || len(info.RepoTags) > 1 {
			return zero, ErrUnsafe
		}
		if len(info.RepoTags) == 1 {
			plan.Previous = info.RepoTags[0]
		}
		var users []struct{ ImageID string }
		if c.read(ctx, "/containers/json?all=1", &users) != nil || users == nil {
			return zero, ErrUnsafe
		}
		for _, u := range users {
			if !domain.Digest(u.ImageID) || u.ImageID == id {
				return zero, ErrUnsafe
			}
		}
	default:
		return zero, ErrUnsafe
	}
	raw, err := json.Marshal([]any{info.RepoTags, info.RepoDigests})
	if err != nil {
		return zero, err
	}
	plan.Generation = domain.Sum(raw)
	return plan, nil
}

func (c *Client) ChangeImage(ctx context.Context, plan ImageMutation) error {
	live, err := c.PlanImage(ctx, plan.ID, plan.Action, plan.Tag)
	if err != nil || plan != live {
		return ErrImageChanged
	}
	route := "/images/" + plan.ID
	switch plan.Action {
	case "tag":
		sep := strings.LastIndexByte(plan.Tag, ':')
		q := url.Values{"repo": {plan.Tag[:sep]}, "tag": {plan.Tag[sep+1:]}}
		if err = c.change(ctx, "POST", route+"/tag?"+q.Encode(), nil, nil); err != nil {
			return err
		}
		if info, err := c.imageByTag(ctx, plan.Tag); err != nil || info.ID != plan.ID {
			return ErrReply
		}
	case "untag":
		// Docker only accepts a mutable name for untag. Repeat the comparison
		// after the lease/permission check, immediately before DELETE. The worker
		// holds the engine lock. Never fall back to deleting by ID or forcing.
		checked := *c
		checked.guard = func(ctx context.Context) error {
			if err := c.guard(ctx); err != nil {
				return err
			}
			current, err := c.PlanImage(ctx, plan.ID, plan.Action, plan.Tag)
			if err != nil || current != plan {
				return ErrImageChanged
			}
			return nil
		}
		var result []struct{ Deleted, Untagged string }
		if err = checked.change(ctx, "DELETE", "/images/"+plan.Tag+"?force=false&noprune=true", nil, &result); err != nil {
			return err
		}
		if len(result) == 0 {
			return ErrReply
		}
		for _, item := range result {
			if item.Deleted != "" || item.Untagged == "" {
				return ErrReply
			}
		}
		after, err := c.InspectImage(ctx, plan.ID)
		if err != nil || !slices.Contains(after.RepoTags, plan.Previous) || slices.Contains(after.RepoTags, plan.Tag) {
			return ErrReply
		}
		if _, err = c.imageByTag(ctx, plan.Tag); err != ErrMissing {
			return ErrReply
		}
	case "remove":
		var result []struct{ Deleted, Untagged string }
		if err = c.change(ctx, "DELETE", route+"?force=false&noprune=true", nil, &result); err != nil {
			return err
		}
		if len(result) == 0 {
			return ErrReply
		}
		if _, err = c.InspectImage(ctx, plan.ID); err != ErrMissing {
			return ErrReply
		}
	default:
		return ErrUnsafe
	}
	return c.check(ctx)
}
