package app

import (
	"context"
	"database/sql"
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Optional, supplied by assemblies with container inventory support.
type VersionRuntime interface {
	VersionImages(context.Context, *sql.Tx, access.Subject, api.ContainerTarget) (api.ContainerHost, []api.VersionImage, error)
	Inventory(context.Context, api.ContainerTarget) (api.ContainerInventory, error)
}

type versionEvidence struct {
	api.VersionReportRow
	Engine string `json:"engine,omitempty"`
}

type imagePlan struct {
	host     api.ContainerHost
	expected []api.VersionImage
}

func (s *Service) versionPlan(ctx context.Context, tx *sql.Tx, a access.Subject, t api.DeployTarget) imagePlan {
	if s.Versions != nil {
		ref := api.ContainerTarget{ProjectID: t.ProjectID, TargetID: t.ID, Revision: t.Revision}
		host, items, err := s.Versions.VersionImages(ctx, tx, a, ref)
		// A file-only deployment (or a reader without engine access) must
		// never infer unrelated daemon content from historical reports.
		if err == nil && host.ContainerTarget == ref && host.Engine != "" {
			for i := range items {
				items[i].Platform = host.Platform
			}
			return imagePlan{host, items}
		}
	}
	return imagePlan{}
}

var imageDigest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

func (s *Service) inspectImages(ctx context.Context, r *versionRead) {
	if len(r.images.expected) == 0 {
		return
	}
	inventory, err := s.Versions.Inventory(ctx, r.images.host.ContainerTarget)
	when := s.Bus.Now().UnixMilli()
	current := map[string]api.ContainerItem{}
	for _, item := range inventory.Containers {
		key := strings.TrimPrefix(item.Name, "/")
		if _, seen := current[key]; seen {
			item = api.ContainerItem{}
		}
		current[key] = item
	}
	r.row.Engine = r.images.host.Engine
	r.row.Images = slices.Clone(r.images.expected)
	for i := range r.row.Images {
		image := &r.row.Images[i]
		image.CheckedAt = when
		item, found := current[image.Name]
		switch {
		case err != nil:
			image.State = "unreachable"
		case inventory.Host != r.images.host:
			image.State = "stale"
		case !found:
			image.State = "missing"
		case !imageDigest.MatchString(item.Image):
			image.State = "unknown"
		default:
			image.Actual = item.Image
			switch {
			case item.State != "running":
				image.State = "stopped"
			case item.Image != image.Expected:
				image.State = "different"
			default:
				image.State = "match"
			}
		}
	}
}

func sameImages(observed, expected []api.VersionImage) bool {
	return slices.EqualFunc(observed, expected, func(got, want api.VersionImage) bool {
		got.Actual, got.State, got.CheckedAt = "", "", 0
		got.Previous = nil
		return got == want
	})
}

// A mismatch, absence or stopped container is actionable even when a
// different component could not be reached. Keep all individual states.
func combinedState(row api.VersionReportRow) string {
	state := fileState(row.File)
	for _, image := range row.Images {
		switch image.State {
		case "stale":
			return "stale"
		case "different", "stopped", "missing":
			if state != "stale" {
				state = "different"
			}
		case "unreachable":
			if state == "match" || state == "empty" || state == "unknown" {
				state = "unreachable"
			}
		case "unknown":
			if state == "match" || state == "empty" {
				state = "unknown"
			}
		case "match":
			if state == "empty" {
				state = "match"
			}
		}
	}
	return state
}
