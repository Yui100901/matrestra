package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// The same verified server binding is used for mount attribution and
// incident snapshots. Reduced installations do not require a Docker engine.
type incidentReader interface {
	MountEngine
	IncidentCatalog(context.Context, api.ContainerTarget) (api.SSHIncidentDocker, error)
}

func (s *Service) incidentReader() incidentReader {
	if s.MountEngine == nil {
		return nil
	}
	r, _ := s.MountEngine().(incidentReader)
	return r
}

func (s *Service) incidentTarget(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding) api.ContainerTarget {
	if reader := s.incidentReader(); reader != nil {
		if ref, err := reader.MountTarget(ctx, tx, a, b); err == nil && ref.ProjectID == "" && ref.TargetID != "" && ref.Revision > 0 {
			return ref
		}
	}
	return api.ContainerTarget{}
}

// A cgroup is evidence only after its complete ID matches a running
// container in the authorized engine. Never persist raw cgroup records.
func attachIncidentProcesses(sample *api.SSHIncident, raw []byte, data *api.SSHIncidentDocker) {
	var claims struct{ Owners map[int]string }
	if json.Unmarshal(raw, &claims) != nil || len(claims.Owners) > len(sample.CPU)+len(sample.Memory)+len(sample.Ports) {
		data.Status = "partial"
		claims.Owners = nil
	}
	hasUnit := map[int]bool{}
	track := func(pid int, unit string) {
		if pid > 0 {
			hasUnit[pid] = hasUnit[pid] || unit != ""
		}
	}
	for _, rows := range [][]api.SSHProcess{sample.CPU, sample.Memory} {
		for _, proc := range rows {
			track(proc.PID, proc.Unit)
		}
	}
	for _, p := range sample.Ports {
		track(p.PID, p.Unit)
	}
	byID := map[string][]int{}
	for pid, container := range claims.Owners {
		unit, observed := hasUnit[pid]
		if observed && !unit && len(container) == 64 {
			byID[container] = append(byID[container], pid)
		}
	}
	items := data.Items[:0]
	for _, item := range data.Items {
		item.PIDs = append([]int{}, byID[item.ID]...)
		slices.Sort(item.PIDs)
		if len(item.PIDs) > 0 || len(item.Ports) > 0 {
			items = append(items, item)
		}
	}
	data.Items = items
}

func (s *Service) addIncidentDocker(ctx context.Context, p snapshotRequest, raw []byte, sample *api.SSHIncident) {
	reader := s.incidentReader()
	if reader == nil || p.docker.TargetID == "" {
		return
	}
	active, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	data, err := reader.IncidentCatalog(active, p.docker)
	if err != nil || data.Status != "ready" && data.Status != "partial" {
		data = api.SSHIncidentDocker{Status: "unavailable", Items: []api.SSHIncidentContainer{}}
	} else {
		attachIncidentProcesses(sample, raw, &data)
	}
	data.ObservedAt = s.Bus.Now().UnixMilli()
	data.Target, data.Revision = p.host.Binding.SSHRef, p.docker.Revision
	sample.Docker = &data
}

// These rows share the node's historical inspection store. Recheck the
// current reader for every response, including after a binding change.
func (s *Service) projectIncidents(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding, rows []api.SSHIncident) {
	if !slices.ContainsFunc(rows, func(item api.SSHIncident) bool { return item.Docker != nil }) {
		return
	}
	ref := s.incidentTarget(ctx, tx, a, b)
	for i := range rows {
		if v := rows[i].Docker; v != nil && (ref.TargetID == "" || v.Target != b.SSHRef || v.Revision != ref.Revision) {
			rows[i].Docker = nil
		}
	}
}
