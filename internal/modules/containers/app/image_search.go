package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/containers/registry"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// Suggestions are ephemeral display hints. Never cache an engine client,
// credentials, the user's grants or a usable binding. All reads must succeed
// (including the final permission check) before publishing an immutable page.
type imageIndex struct {
	mu    sync.Mutex
	pages []imagePage
}

type imageSource struct {
	owner    access.Subject
	ref      api.ContainerTarget
	registry bool
}

type imagePage struct {
	imageSource
	stamp, cursor string
	at            time.Time
	items         []imageHint
	bytes         int
}

type imageHint struct{ id, name, aliases string }

const imageLifetime = 15 * time.Minute

func imageStamp(b binding) string {
	data, _ := json.Marshal(b)
	return domain.Sum(data)
}

func (p *imagePage) add(id, name, aliases string) bool {
	n := len(id) + len(name) + len(aliases)
	if len(p.items) >= 512 || p.bytes+n > 128<<10 {
		return false
	}
	p.items = append(p.items, imageHint{id, name, aliases})
	p.bytes += n
	return true
}

func (p imagePage) stale(now time.Time) bool {
	return now.Before(p.at) || now.Sub(p.at) >= imageLifetime
}

func (c *imageIndex) publish(now time.Time, b binding, page imagePage) {
	page.imageSource = imageSource{b.Actor, b.Host.ContainerTarget, b.Registry.Target != ""}
	page.stamp, page.at = imageStamp(b), now
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	// Newest first. Restarting a registry listing invalidates older pages
	// whose tags may have been removed. A failed listing publishes nothing.
	c.pages = slices.DeleteFunc(c.pages, func(old imagePage) bool {
		if old.stale(now) || old.imageSource == page.imageSource &&
			(old.stamp != page.stamp || page.cursor == "" || old.cursor == page.cursor) {
			return true
		}
		if old.owner == page.owner {
			count++
			return count >= 12
		}
		return false
	})
	if len(page.items) > 0 {
		c.pages = append([]imagePage{page}, c.pages[:min(63, len(c.pages))]...)
	}
}

func (c *imageIndex) recent(now time.Time, owner access.Subject) []imagePage {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pages = slices.DeleteFunc(c.pages, func(p imagePage) bool { return p.stale(now) })
	var pages []imagePage
	for _, p := range c.pages {
		if p.owner == owner {
			pages = append(pages, p)
		}
	}
	return pages
}

func (s *Service) rememberImages(b binding, images []api.ContainerImage) {
	var page imagePage
	for _, image := range images {
		if !domain.Digest(image.ID) {
			continue
		}
		name := "无标签镜像"
		var aliases strings.Builder
		for _, tag := range image.Tags {
			if aliases.Len() >= 4096 {
				break
			}
			if len(tag) <= 384 && engine.ValidImageTag(tag) {
				if aliases.Len() == 0 {
					name = tag
				}
				aliases.WriteString(tag + " ")
			}
		}
		for _, ref := range image.Digests {
			if aliases.Len() >= 8192 {
				break
			}
			if _, digest, ok := strings.Cut(ref, "@"); ok {
				ref = digest
			}
			if domain.Digest(ref) {
				aliases.WriteString(ref + " ")
			}
		}
		if !page.add(image.ID, name, aliases.String()) {
			break
		}
	}
	s.imageIndex.publish(s.Bus.Now(), b, page)
}

func (s *Service) rememberTags(b binding, repo, cursor string, tags []string, digest string) {
	page := imagePage{cursor: cursor}
	for _, tag := range tags {
		if registry.ValidTag(tag) && !page.add(tag, repo+":"+tag, digest) {
			break
		}
	}
	s.imageIndex.publish(s.Bus.Now(), b, page)
}

// FindImages performs local authorization only. In particular it must not
// open an SSH session, contact a registry, resolve a tag or schedule work.
func (s *Service) FindImages(ctx context.Context, tx *sql.Tx, a access.Subject, into *search.Collector) error {
	pages := s.imageIndex.recent(s.Bus.Now(), a)
	if len(pages) == 0 {
		return nil
	}
	projects, err := into.Parents("projects")
	if err != nil {
		return err
	}
	type checked struct{ stamp, host string }
	seen := map[imageSource]checked{}
	for _, p := range pages {
		project, ok := projects[p.ref.ProjectID]
		if !ok {
			continue
		}
		source, known := seen[p.imageSource]
		if !known {
			var b binding
			if p.registry && p.ref.TargetID == "" {
				b, _, err = s.projectRegistry(ctx, tx, a, p.ref, true)
			} else {
				point := "containers.read"
				if p.registry {
					point = "containers.image"
				}
				b, _, err = s.bind(ctx, tx, a, p.ref, point, api.GraphRef{}, p.registry)
			}
			if err == nil {
				source = checked{imageStamp(b), b.Host.Name}
			} else if !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			seen[p.imageSource] = source
		}
		if source.stamp != p.stamp {
			continue
		}
		parent, status := project, "inventoried"
		if source.host != "" {
			parent += " · " + source.host
		}
		if p.registry {
			status = "registry"
		}
		for _, item := range p.items {
			into.Add(api.ResourceHit{Kind: "image", ID: item.id, Name: item.name, ParentID: p.ref.ProjectID,
				TargetID: p.ref.TargetID, Parent: parent, Status: status}, "Docker 镜像", item.aliases)
		}
	}
	return nil
}
