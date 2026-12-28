package engine

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
)

// The image API's virtual size includes lower layers. Only paths verified
// against the driver's local store may be candidates for disk accounting.
type MountImage struct {
	ID         string
	Size       int64
	Referenced bool
	Layers     []string
}
type MountVolume struct {
	Name, Path string
	Referenced bool
}
type MountCatalog struct {
	Images  []MountImage
	Volumes []MountVolume
	Limited bool
}

var layerID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func imageLayers(root, upper, lower string) []string {
	if upper == "" {
		return nil
	}
	dirs := []string{upper}
	if lower != "" {
		dirs = append(dirs, strings.Split(lower, ":")...)
	}
	if len(dirs) > 128 {
		return nil
	}
	for _, p := range dirs {
		id := path.Base(path.Dir(p))
		if !layerID.MatchString(id) || p != path.Join(root, "overlay2", id, "diff") {
			return nil
		}
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

func (c *Client) MountCatalog(ctx context.Context) (MountCatalog, error) {
	var out MountCatalog
	var info struct{ ID, DockerRootDir, Driver string }
	var containers []struct {
		ImageID string
		Mounts  []struct{ Type, Name string }
	}
	var images []struct {
		ID   string
		Size int64
	}
	var volumes struct {
		Volumes  []volume
		Warnings []string
	}
	if c.read(ctx, "/info", &info) != nil || info.ID != c.host.ID || info.ID == "" ||
		c.read(ctx, "/containers/json?all=1", &containers) != nil || containers == nil || len(containers) > 512 ||
		c.read(ctx, "/images/json?all=1", &images) != nil || images == nil || len(images) > 512 ||
		c.read(ctx, "/volumes", &volumes) != nil || len(volumes.Volumes) > 1024 {
		return out, ErrReply
	}
	root := info.DockerRootDir
	local := path.IsAbs(root) && root != "/" && path.Clean(root) == root && len(root) < 512 && !strings.ContainsAny(root, "\x00\r\n")
	usedImages, usedVolumes := map[string]bool{}, map[string]bool{}
	for _, row := range containers {
		usedImages[row.ImageID] = true
		for _, m := range row.Mounts {
			if m.Type == "volume" {
				usedVolumes[m.Name] = true
			}
		}
	}
	out.Limited = len(volumes.Warnings) > 0
	seen := map[string]bool{}
	for _, row := range images {
		if !domain.Digest(row.ID) || row.Size < 0 {
			out.Limited = true
			continue
		}
		if seen[row.ID] {
			continue
		}
		if len(out.Images) >= 64 {
			out.Limited = true
			break
		}
		seen[row.ID] = true
		item := MountImage{ID: row.ID, Size: row.Size, Referenced: usedImages[row.ID]}
		if local && info.Driver == "overlay2" {
			var image struct {
				ID          string
				GraphDriver struct {
					Name string
					Data struct{ UpperDir, LowerDir string }
				}
			}
			if c.read(ctx, "/images/"+row.ID+"/json", &image) == nil && image.ID == row.ID && image.GraphDriver.Name == "overlay2" {
				item.Layers = imageLayers(root, image.GraphDriver.Data.UpperDir, image.GraphDriver.Data.LowerDir)
			}
		}
		out.Images = append(out.Images, item)
	}
	seen = map[string]bool{}
	for _, v := range volumes.Volumes {
		if !domain.Name.MatchString(v.Name) || seen[v.Name] {
			out.Limited = true
			continue
		}
		if len(out.Volumes) >= 128 {
			out.Limited = true
			break
		}
		seen[v.Name] = true
		item := MountVolume{Name: v.Name, Referenced: usedVolumes[v.Name]}
		if local && v.local() && v.Mountpoint == path.Join(root, "volumes", v.Name, "_data") {
			item.Path = v.Mountpoint
		}
		out.Volumes = append(out.Volumes, item)
	}
	if ctx.Err() != nil {
		return MountCatalog{}, ctx.Err()
	}
	return out, nil
}
