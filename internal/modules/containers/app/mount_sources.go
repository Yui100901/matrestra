package app

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// A project-scoped container reader must never gain server-wide inventory.
func (s *Service) MountTarget(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding) (api.ContainerTarget, error) {
	if err := s.serverRead(ctx, tx, a, b.NodeID); err != nil {
		return api.ContainerTarget{}, err
	}
	cfg, err := serverSetting(ctx, tx, a.Space, b.NodeID)
	if err != nil {
		return api.ContainerTarget{}, err
	}
	ref := api.ContainerTarget{TargetID: serverPrefix + b.NodeID, Revision: cfg.Config.Revision}
	bound, _, err := s.bindServer(ctx, tx, a, ref, "containers.read", api.GraphRef{}, false)
	if err != nil || bound.Machine.Binding != b {
		return api.ContainerTarget{}, access.ErrDenied
	}
	return ref, nil
}

func (s *Service) MountScan(ctx context.Context, ref api.ContainerTarget) (contract.MountSources, error) {
	var out contract.MountSources
	if ref.ProjectID != "" || !strings.HasPrefix(ref.TargetID, serverPrefix) {
		return out, access.ErrDenied
	}
	err := s.observe(ctx, ref, "containers.read", false, func(b binding, p Policy, guard Guard) error {
		return s.Connect(ctx, b.Actor, b.Machine, p, guard, func(c Engine) error {
			r, ok := c.(interface {
				MountCatalog(context.Context) (engine.MountCatalog, error)
			})
			if !ok {
				return access.ErrConflict
			}
			data, err := r.MountCatalog(ctx)
			if err != nil {
				return err
			}
			out = mountSources(data)
			return nil
		})
	})
	if err != nil {
		return contract.MountSources{}, err
	}
	return out, nil
}

func mountSources(data engine.MountCatalog) contract.MountSources {
	out := contract.MountSources{Limited: data.Limited}
	owners := map[string][]string{}
	used := map[string]bool{}
	var paths []string
	for _, img := range data.Images {
		used[img.ID] = img.Referenced
		for _, p := range img.Layers {
			if len(owners[p]) == 0 {
				paths = append(paths, p)
			}
			if !slices.Contains(owners[p], img.ID) {
				owners[p] = append(owners[p], img.ID)
			}
		}
	}
	for _, img := range data.Images {
		item := contract.MountSource{Item: api.SSHMountObject{Kind: "image", Name: img.ID, EngineID: img.ID, Referenced: img.Referenced, LogicalBytes: &img.Size}}
		for _, p := range img.Layers {
			if len(owners[p]) == 1 {
				item.Paths = append(item.Paths, p)
			}
		}
		if len(img.Layers) == 0 {
			item.Item.State = "unverified"
		} else if len(item.Paths) == 0 {
			item.Item.State = "shared"
		}
		out.Objects = append(out.Objects, item)
	}
	for _, v := range data.Volumes {
		item := contract.MountSource{Item: api.SSHMountObject{Kind: "volume", Name: sanitize.Redact(v.Name), Referenced: v.Referenced}}
		if v.Path == "" {
			item.Item.State = "unverified"
		} else {
			item.Paths = []string{v.Path}
		}
		out.Objects = append(out.Objects, item)
	}
	// Each distinct set of owners gets one row and every layer one path.
	groups := map[string]int{}
	for _, p := range paths {
		ids := owners[p]
		if len(ids) < 2 {
			continue
		}
		slices.Sort(ids)
		key := strings.Join(ids, ",")
		idx, ok := groups[key]
		if !ok {
			if len(groups) >= 64 {
				out.Limited = true
				continue
			}
			idx = len(out.Objects)
			groups[key] = idx
			out.Objects = append(out.Objects, contract.MountSource{Item: api.SSHMountObject{Kind: "shared_layer", SharedBy: ids,
				Referenced: slices.ContainsFunc(ids, func(id string) bool { return used[id] })}})
		}
		out.Objects[idx].Paths = append(out.Objects[idx].Paths, p)
	}
	return out
}
