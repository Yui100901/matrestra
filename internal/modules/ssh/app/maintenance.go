package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) MaintenanceImpact(ctx context.Context, in api.SSHInspectionRequest) (api.SSHMaintenanceImpact, error) {
	out := api.SSHMaintenanceImpact{Items: []api.SSHMaintenanceMatch{}}
	err := s.Run(ctx, "ssh.maintenance_impact", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if len(in.Targets) == 0 || len(in.Targets) > 32 || in.Action != "maintenance" {
			return access.ErrInvalid
		}
		if (in.StartsAt != 0 || in.EndsAt != 0) && (in.StartsAt <= 0 || in.StartsAt >= in.EndsAt || in.EndsAt > 253402300799999) {
			return access.ErrInvalid
		}
		if err := s.maintenanceGroup(ctx, tx, a, in); err != nil {
			return err
		}
		selected := map[string]api.SSHRef{}
		bindings := map[string]api.SSHBinding{}
		for _, target := range in.Targets {
			id := target.Target.NodeID
			if _, exists := selected[id]; id == "" || exists {
				return access.ErrInvalid
			}
			n, b, err := s.metricAccess(ctx, tx, a, id)
			if err != nil {
				return err
			}
			if err = s.Background(ctx, tx, a, "ssh.manage", nodes.Scope(n.Node)); err != nil {
				return err
			}
			if b.SSHRef != target.Target {
				return access.ErrConflict
			}
			v, err := readInspections(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			if v.Revision != target.Revision {
				return access.ErrConflict
			}
			selected[id] = b.SSHRef
			bindings[id] = b
		}
		if s.MaintenanceTasks != nil && s.Bus.Require(ctx, tx, "ops") == nil {
			tasks, err := s.MaintenanceTasks(ctx, tx, a, selected, in.StartsAt, in.EndsAt)
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			if err == nil {
				out.Tasks, out.OpsChecked = tasks, true
			}
		}
		if s.MaintenanceDelivery != nil && s.Bus.Require(ctx, tx, "delivery") == nil && s.Bus.Require(ctx, tx, "projects") == nil {
			work, err := s.MaintenanceDelivery(ctx, tx, a, bindings, in.StartsAt, in.EndsAt)
			if err != nil && !errors.Is(err, access.ErrDenied) {
				return err
			}
			if err == nil {
				out.Delivery = work
			}
		}
		if s.MaintenanceOptions != nil {
			var err error
			out.Items, err = s.MaintenanceOptions(ctx, tx, a, selected)
			return err
		}
		return nil
	})
	if err != nil {
		return api.SSHMaintenanceImpact{}, err
	}
	return out, nil
}

// Looking up another location must not require or grant permission to probe it.
func (s *Service) MaintenanceRevision(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (int64, error) {
	_, b, err := s.load(ctx, tx, a, id, "ssh.read")
	if err != nil {
		return 0, err
	}
	if b.State != "trusted" || b.Trusted != b.Observed || b.Trusted.Fingerprint == "" || b.NodeID != id {
		return 0, access.ErrDenied
	}
	versions, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, b.CredentialID)
	if err != nil {
		return 0, err
	}
	if versions[b.CredentialID] != b.Version {
		return 0, access.ErrConflict
	}
	return b.Revision, nil
}

// Only selected configuration facts can be approved. This also prevents
// volatile CPU or free memory values from being copied to other servers.
func factsOnly(sample *api.SSHServerSample, fields []string) *api.SSHServerSample {
	if sample == nil {
		return nil
	}
	include := func(field string) bool { return len(fields) == 0 || slices.Contains(fields, field) }
	v := api.SSHServerSample{Disks: []api.SSHDisk{}, Load: []float64{}, Unavailable: []string{}}
	if include("system") {
		v.System = sample.System
	}
	if include("kernel") {
		v.Kernel = sample.Kernel
	}
	if include("arch") {
		v.Arch = sample.Arch
	}
	if include("cpuModel") {
		v.CPUModel = sample.CPUModel
	}
	if include("cpus") {
		v.CPUs = sample.CPUs
	}
	if include("memoryBytes") {
		v.MemoryBytes = sample.MemoryBytes
	}
	if include("swapBytes") {
		v.SwapBytes = sample.SwapBytes
	}
	if include("cgroup") {
		v.Cgroup = sample.Cgroup
	}
	if include("docker") {
		v.Docker = sample.Docker
	}
	if include("compose") {
		v.Compose = sample.Compose
	}
	if include("disks") {
		for _, disk := range sample.Disks {
			v.Disks = append(v.Disks, api.SSHDisk{Mount: disk.Mount, TotalBytes: disk.TotalBytes})
		}
	}
	return &v
}

type maintenanceLinks struct {
	Actor     access.Subject
	Binding   api.SSHRef
	Window    api.SSHMaintenance
	Addresses []api.ServiceRef
}

func (s *Service) updateSilence(ctx context.Context, tx *sql.Tx, a access.Subject, t api.SSHInspectionTarget, m api.SSHMaintenance) error {
	links, err := readSilence(ctx, tx, a.Space, t.Target.NodeID)
	if err != nil {
		return err
	}
	now := s.Bus.Now().UnixMilli()
	links = slices.DeleteFunc(links, func(v maintenanceLinks) bool {
		return v.Window.ID == m.ID || v.Window.EndedAt != 0 || v.Window.EndsAt <= now || v.Binding != t.Target
	})
	if len(t.Services) > 0 {
		if s.MaintenanceTarget == nil {
			return access.ErrDenied
		}
		for i, ref := range t.Services {
			if ref.ID == "" || ref.Revision < 1 || ref.AddressID == "" || slices.Contains(t.Services[:i], ref) {
				return access.ErrInvalid
			}
			if err := s.MaintenanceTarget(ctx, tx, a, t.Target, ref); err != nil {
				return err
			}
			if err := s.Audit(ctx, tx, a, "ssh.service_silence", ref.ID+"."+ref.AddressID); err != nil {
				return err
			}
		}
		links = append(links, maintenanceLinks{a, t.Target, m, t.Services})
	}
	data := []byte{}
	if len(links) != 0 {
		data, err = json.Marshal(links)
		if err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE ssh_inspections SET silence=? WHERE space_id=? AND node_id=?`, data, a.Space, t.Target.NodeID)
	return err
}

func readSilence(ctx context.Context, tx *sql.Tx, space, node string) ([]maintenanceLinks, error) {
	var raw []byte
	if err := tx.QueryRowContext(ctx, `SELECT silence FROM ssh_inspections WHERE space_id=? AND node_id=?`, space, node).Scan(&raw); err != nil || len(raw) == 0 {
		return nil, err
	}
	var links []maintenanceLinks
	if raw[0] == '{' {
		// Previously one active silence was stored as a single object.
		links = make([]maintenanceLinks, 1)
		return links, json.Unmarshal(raw, &links[0])
	}
	err := json.Unmarshal(raw, &links)
	return links, err
}

// ServiceMuted is invoked inside the service observation transaction. A
// missing binding, revoked grant or policy edit must not suppress an alert.
func (s *Service) ServiceMuted(ctx context.Context, tx *sql.Tx, space string, ref api.ServiceRef, addr api.ServiceAddress, now int64) bool {
	if addr.Source != "ssh" || addr.ID != ref.AddressID || s.Bus.Require(ctx, tx, "ssh") != nil {
		return false
	}
	links, err := readSilence(ctx, tx, space, addr.Target)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(links, func(v maintenanceLinks) bool {
		return s.linkMuted(ctx, tx, space, ref, addr, now, v)
	})
}

func (s *Service) linkMuted(ctx context.Context, tx *sql.Tx, space string, ref api.ServiceRef, addr api.ServiceAddress, now int64, v maintenanceLinks) bool {
	if !maintenanceActive(&v.Window, now) || v.Actor.Space != space || v.Binding.NodeID != addr.Target || v.Binding.Revision != addr.SourceRevision || !slices.Contains(v.Addresses, ref) {
		return false
	}
	if s.MaintenanceTarget == nil || s.MaintenanceTarget(ctx, tx, v.Actor, v.Binding, ref) != nil {
		return false
	}
	n, b, err := s.load(ctx, tx, v.Actor, addr.Target, "ssh.manage")
	if err != nil || b.SSHRef != v.Binding || b.State != "trusted" || b.Trusted != b.Observed ||
		s.Background(ctx, tx, v.Actor, "ssh.collect", nodes.Scope(n.Node)) != nil {
		return false
	}
	versions, err := s.Vault.ConnectionVersions(ctx, tx, space, b.CredentialID)
	return err == nil && versions[b.CredentialID] == b.Version
}

func inspectionCadence(hours, minutes int) int64 {
	return int64(hours*60+minutes) * time.Minute.Milliseconds()
}

func baselineFields(in api.SSHInspectionRequest) bool {
	if in.Action != "baseline" {
		return in.ReferenceID == "" && len(in.Fields) == 0
	}
	if in.ReferenceID != "" && !slices.ContainsFunc(in.Targets, func(t api.SSHInspectionTarget) bool { return t.Target.NodeID == in.ReferenceID }) {
		return false
	}
	for i, field := range in.Fields {
		if slices.Contains(in.Fields[:i], field) || !slices.Contains([]string{"system", "kernel", "arch", "cpuModel", "cpus", "memoryBytes", "swapBytes", "cgroup", "docker", "compose", "disks"}, field) {
			return false
		}
	}
	return true
}
