package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

type MountEngine interface {
	MountTarget(context.Context, *sql.Tx, access.Subject, api.SSHBinding) (api.ContainerTarget, error)
	MountScan(context.Context, api.ContainerTarget) (contract.MountSources, error)
}

type mountEvidence struct {
	Boot     string `json:"boot"`
	Identity string `json:"identity"`
	Total    int64  `json:"total"`
}
type mountPlan struct {
	snapshotRequest
	query    api.SSHMountQuery
	evidence mountEvidence
	sources  contract.MountSources
	engine   api.ContainerTarget
}

// Fresh, server-collected evidence is required even when the request names
// a syntactically valid mount. A later sample must identify the same boot,
// mount, device, binding and capacity.
func (s *Service) mountObservation(ctx context.Context, tx *sql.Tx, p mountPlan, initial bool) (mountEvidence, error) {
	var at int64
	var raw []byte
	b := p.host.Binding
	err := tx.QueryRowContext(ctx, `SELECT b.sampled_at,m.resources FROM ssh_bindings b
 LEFT JOIN ssh_metric_samples m ON m.space_id=b.space_id AND m.node_id=b.node_id
 AND m.observed_at=b.sampled_at
 WHERE b.space_id=? AND b.node_id=? AND b.revision=? AND b.sampled_at>0 ORDER BY m.seq DESC LIMIT 1`, p.actor.Space, b.NodeID, b.Revision).Scan(&at, &raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return mountEvidence{}, err
	}
	if at < p.query.SampledAt || initial && at != p.query.SampledAt || at+freshness.Milliseconds() <= s.Bus.Now().UnixMilli() {
		return mountEvidence{}, access.ErrConflict
	}
	var detail resources
	if json.Unmarshal(raw, &detail) != nil {
		return mountEvidence{}, nil
	}
	for _, disk := range detail.Disks {
		if disk.Mount == p.query.Mount && disk.TotalBytes > 0 {
			return mountEvidence{Boot: detail.Boot, Identity: detail.Mounts[disk.Mount], Total: disk.TotalBytes}, nil
		}
	}
	return mountEvidence{}, nil
}

func (s *Service) mountPlan(ctx context.Context, tx *sql.Tx, a access.Subject, in api.SSHMountQuery, initial bool) (mountPlan, error) {
	var p mountPlan
	host, err := s.Freeze(ctx, tx, a, in.Target.NodeID)
	if err != nil {
		return p, err
	}
	if host.Binding.SSHRef != in.Target {
		return p, access.ErrConflict
	}
	p.actor, p.host, p.query = a, host, in
	if err = s.snapshotGuard(ctx, tx, p.snapshotRequest); err != nil {
		return p, err
	}
	p.evidence, err = s.mountObservation(ctx, tx, p, initial)
	if err != nil || p.evidence.Boot == "" || p.evidence.Identity == "" {
		return p, err
	}
	b := host.Binding
	if s.MountProjects != nil {
		p.sources, err = s.MountProjects(ctx, tx, a, b)
		if err != nil {
			return p, err
		}
	}
	if s.OpsRoot != nil {
		root, err := s.OpsRoot(ctx, tx, a, b.NodeID)
		if err == nil && root != "" && root != "/" && hostpolicy.CheckOperation(ctx, tx, s.Protected, b.Trusted.Fingerprint, "read") == nil {
			p.sources.Objects = append(p.sources.Objects, contract.MountSource{Item: api.SSHMountObject{Kind: "ops"}, Paths: []string{root}})
		}
	}
	if s.MountEngine != nil {
		if engine := s.MountEngine(); engine != nil {
			if ref, err := engine.MountTarget(ctx, tx, a, b); err == nil {
				p.engine = ref
			}
		}
	}
	return p, nil
}

func (s *Service) mountGuard(ctx context.Context, tx *sql.Tx, p mountPlan) error {
	next, err := s.mountPlan(ctx, tx, p.actor, p.query, false)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(p, next) {
		return access.ErrConflict
	}
	return nil
}

// Serialize scans for aliases of the same host, including aliases in other
// spaces. The scanner also has its own filesystem, entry and time budgets.
var mountActive sync.Map

func (s *Service) MountAttribution(ctx context.Context, in api.SSHMountQuery) (api.SSHMountAttribution, error) {
	var p mountPlan
	var out api.SSHMountAttribution
	if len(in.Mount) > 512 || !path.IsAbs(in.Mount) || path.Clean(in.Mount) != in.Mount || strings.ContainsAny(in.Mount, "\x00\r\n") || in.SampledAt <= 0 {
		return out, access.ErrInvalid
	}
	err := s.Run(ctx, "ssh.mount_attribution", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		p, err = s.mountPlan(ctx, tx, a, in, true)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ssh.mount_attribution", in.Target.NodeID)
	})
	if err != nil {
		return out, err
	}
	key := p.host.Binding.Trusted.Fingerprint
	if _, active := mountActive.LoadOrStore(key, true); active {
		return out, access.ErrConflict
	}
	defer mountActive.Delete(key)
	out = api.SSHMountAttribution{Mount: in.Mount, SampledAt: in.SampledAt, Status: "unknown", Items: []api.SSHMountObject{}, Notes: []string{}}
	if p.evidence.Boot == "" || p.evidence.Identity == "" {
		out.Notes = append(out.Notes, "identity")
		return out, nil
	}
	sources := p.sources
	if p.engine.TargetID != "" {
		active, cancel := context.WithTimeout(ctx, 10*time.Second)
		data, err := s.MountEngine().MountScan(active, p.engine)
		cancel()
		if err == nil {
			sources.Objects = append(sources.Objects, data.Objects...)
			sources.Limited = sources.Limited || data.Limited
		} else {
			out.Notes = append(out.Notes, "engine")
		}
	}
	request, items := mountRequest(p, sources, &out)
	if len(request.Rows) > 0 {
		raw, err := s.scanMount(ctx, p, request)
		if err != nil {
			out.Notes = append(out.Notes, "scan")
		} else if result, ok := mountResult(out, request, items, raw); ok {
			out = result
			out.ObservedAt = s.Bus.Now().UnixMilli()
		} else {
			out.Notes = append(out.Notes, "identity")
		}
	} else {
		out.Notes = append(out.Notes, "unmeasured")
	}
	err = s.Run(ctx, "ssh.mount_result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != p.actor {
			return access.ErrDenied
		}
		return s.mountGuard(ctx, tx, p)
	})
	if err != nil {
		return api.SSHMountAttribution{}, err
	}
	return out, nil
}
