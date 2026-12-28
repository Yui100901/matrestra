package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/json"
	"io"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
	"github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
	"golang.org/x/crypto/ssh"
)

//go:embed incident.py
var incidentScript string

const incidentLimit = 20

var incidentTool = remote.Script{Ready: "matrestra-incident-v1", Source: "command -v python3 >/dev/null || unavailable\necho matrestra-incident-v1\nexec timeout 25 python3 -I -c '" + strings.ReplaceAll(strings.ReplaceAll(incidentScript, "\r\n", "\n"), "'", "'\\''") + "'"}

var safeProcess = regexp.MustCompile(`^[a-zA-Z0-9._@:+/-]{1,32}$`)

func processName(name string) string {
	if !safeProcess.MatchString(name) {
		return "…"
	}
	return sanitize.Redact(name)
}
func cleanUnit(name string) string {
	if !systemName.MatchString(name) {
		return ""
	}
	return sanitize.Redact(name)
}

func decodeIncident(raw []byte) (api.SSHIncident, error) {
	var out api.SSHIncident
	if json.Unmarshal(raw, &out) != nil || out.IntervalMS < 1 || out.IntervalMS > 25000 || len(out.CPU) > 20 || len(out.Memory) > 20 || len(out.Ports) > 128 || len(out.Notes) > 5 {
		return api.SSHIncident{}, access.ErrInvalid
	}
	for _, set := range [][]api.SSHProcess{out.CPU, out.Memory} {
		for i := range set {
			p := &set[i]
			if p.PID <= 0 || p.RSS < 0 || p.CPU < 0 || p.CPU > 1e8 {
				return api.SSHIncident{}, access.ErrInvalid
			}
			p.Unit, p.Name = cleanUnit(p.Unit), processName(p.Name)
		}
	}
	for i := range out.Ports {
		p := &out.Ports[i]
		addr, err := netip.ParseAddr(p.Address)
		if err != nil || addr.Zone() != "" || p.Port < 1 || p.Port > 65535 || p.PID < 0 || !slices.Contains([]string{"tcp", "tcp6", "udp", "udp6"}, p.Protocol) {
			return api.SSHIncident{}, access.ErrInvalid
		}
		p.Unit, p.Process = cleanUnit(p.Unit), processName(p.Process)
		if p.PID == 0 {
			p.Unit, p.Process = "", ""
		}
	}
	for _, code := range out.Notes {
		if !slices.Contains([]string{"process_limit", "process_partial", "port_limit", "port_partial", "owner_partial"}, code) {
			return api.SSHIncident{}, access.ErrInvalid
		}
	}
	if out.CPU == nil || out.Memory == nil || out.Ports == nil || out.Notes == nil {
		return api.SSHIncident{}, access.ErrInvalid
	}
	// Docker evidence can only come from the separately authorized engine.
	out.Docker = nil
	out.Status = "ready"
	if len(out.Notes) > 0 {
		out.Status = "partial"
	}
	return out, nil
}

type snapshotRequest struct {
	actor  access.Subject
	host   contract.Target
	dirs   []api.SSHDirectoryUsage
	docker api.ContainerTarget
}

func (s *Service) directories(ctx context.Context, tx *sql.Tx, p snapshotRequest) []api.SSHDirectoryUsage {
	a, b := p.actor, p.host.Binding
	var dirs []api.SSHDirectoryUsage
	if s.OpsRoot != nil {
		root, err := s.OpsRoot(ctx, tx, a, b.NodeID)
		if err == nil && root != "" && hostpolicy.CheckOperation(ctx, tx, s.Protected, b.Trusted.Fingerprint, "read") == nil {
			dirs = append(dirs, api.SSHDirectoryUsage{Kind: "ops", Root: root})
		}
	}
	if s.BackgroundSpace(ctx, tx, a, "platform.modules") == nil && s.Bus.Require(ctx, tx, "delivery") == nil {
		installed := make([]hostpolicy.Role, 0, len(s.Protected))
		for _, h := range s.Protected {
			installed = append(installed, hostpolicy.Role{Host: h})
		}
		_, dest, err := hostpolicy.Resolve(ctx, tx, installed, a.Space, b.NodeID, b.Trusted.Fingerprint, b.User)
		if err == nil && dest.Stage != "" && dest.Root != "" && !slices.ContainsFunc(dirs, func(d api.SSHDirectoryUsage) bool { return d.Root == dest.Root }) {
			dirs = append(dirs, api.SSHDirectoryUsage{Kind: "delivery", Root: dest.Root})
		}
	}
	return dirs
}

func (s *Service) snapshotGuard(ctx context.Context, tx *sql.Tx, p snapshotRequest) error {
	if err := s.unitGuard(ctx, tx, p.actor, unitPlan{Command: api.UnitCommand{NodeID: p.host.Binding.NodeID}, Host: p.host}, false); err != nil {
		return err
	}
	var connected bool
	if err := tx.QueryRowContext(ctx, `SELECT probe_status='connected' FROM ssh_bindings WHERE space_id=? AND node_id=? AND revision=?`, p.actor.Space, p.host.Binding.NodeID, p.host.Binding.Revision).Scan(&connected); err != nil {
		return err
	}
	if !connected || len(p.dirs) > 0 && !slices.Equal(s.directories(ctx, tx, p), p.dirs) {
		return access.ErrConflict
	}
	return s.Check(ctx, tx, "vault.use")
}

func (s *Service) snapshot(ctx context.Context, ref api.SSHRef, usage bool) (snapshotRequest, []byte, error) {
	var p snapshotRequest
	action := "ssh.incident"
	if usage {
		action = "ssh.directory_usage"
	}
	err := s.Run(ctx, action, "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		host, err := s.Freeze(ctx, tx, a, ref.NodeID)
		if err != nil {
			return err
		}
		if host.Binding.SSHRef != ref {
			return access.ErrConflict
		}
		p.actor, p.host = a, host
		if usage {
			p.dirs = s.directories(ctx, tx, p)
			if len(p.dirs) == 0 {
				return access.ErrDenied
			}
		}
		if err = s.snapshotGuard(ctx, tx, p); err != nil {
			return err
		}
		if !usage {
			p.docker = s.incidentTarget(ctx, tx, a, host.Binding)
		}
		return s.Audit(ctx, tx, a, action, ref.NodeID)
	})
	if err != nil {
		return snapshotRequest{}, nil, err
	}
	roots := []string{}
	for _, item := range p.dirs {
		roots = append(roots, item.Root)
	}
	raw, err := json.Marshal(roots)
	if err != nil {
		return p, nil, err
	}
	var output []byte
	active, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.snapshotGuard(ctx, tx, p); err != nil {
			return err
		}
		if p.docker.TargetID != "" && s.incidentTarget(ctx, tx, p.actor, p.host.Binding) != p.docker {
			return access.ErrDenied
		}
		return nil
	}
	if p.docker.TargetID != "" {
		raw = []byte(`{"containers":true}`)
	}
	err = s.Connect(active, p.actor, p.host, guard, func(c *ssh.Client) error {
		session := remote.Session{Client: c, Recheck: func() error { return s.Bus.DB.Write(active, guard) }}
		code, err := incidentTool.Run(session, string(raw)+"\n", io.Discard, func(r io.Reader) error {
			var err error
			output, err = io.ReadAll(io.LimitReader(r, 128<<10))
			return err
		})
		if code != 0 || err != nil {
			return access.ErrConflict
		}
		return nil
	})
	return p, output, err
}

func (s *Service) Incident(ctx context.Context, ref api.SSHRef) (api.SSHIncident, error) {
	p, raw, err := s.snapshot(ctx, ref, false)
	if err != nil && p.host.Binding.State == "" {
		return api.SSHIncident{}, err
	}
	sample, parseErr := decodeIncident(raw)
	if err != nil || parseErr != nil {
		sample = api.SSHIncident{Status: "failed", CPU: []api.SSHProcess{}, Memory: []api.SSHProcess{}, Ports: []api.SSHListener{}, Notes: []string{}}
	}
	sample.ID, sample.CreatedAt = rand.Text(), s.Bus.Now().UnixMilli()
	if sample.Status != "failed" {
		s.addIncidentDocker(ctx, p, raw, &sample)
	}
	err = s.Run(ctx, "ssh.incident_result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != p.actor {
			return access.ErrDenied
		}
		if err := s.snapshotGuard(ctx, tx, p); err != nil {
			return err
		}
		v, err := readInspections(ctx, tx, a.Space, ref.NodeID)
		if err != nil {
			return err
		}
		if sample.Docker != nil && s.incidentTarget(ctx, tx, a, p.host.Binding) != p.docker {
			sample.Docker = nil
		}
		v.Incidents = append([]api.SSHIncident{sample}, v.Incidents[:min(len(v.Incidents), incidentLimit-1)]...)
		if err = saveInspections(ctx, tx, a.Space, ref.NodeID, v); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "ssh.incident_"+sample.Status, ref.NodeID)
	})
	if err != nil {
		return api.SSHIncident{}, err
	}
	return sample, nil
}

func (s *Service) MountUsage(ctx context.Context, ref api.SSHRef) (api.SSHMountReport, error) {
	p, raw, err := s.snapshot(ctx, ref, true)
	if err != nil {
		return api.SSHMountReport{}, err
	}
	var rows []api.SSHDirectoryUsage
	if json.Unmarshal(raw, &rows) != nil || len(rows) != len(p.dirs) {
		return api.SSHMountReport{}, access.ErrConflict
	}
	for i := range rows {
		v := &rows[i]
		if !v.Complete {
			*v = p.dirs[i]
			continue
		}
		m := v.Mount
		if !path.IsAbs(m) || path.Clean(m) != m || len(m) > 512 || strings.IndexFunc(m, unicode.IsControl) >= 0 ||
			m != "/" && m != p.dirs[i].Root && !strings.HasPrefix(p.dirs[i].Root, m+"/") || v.Bytes < 0 {
			return api.SSHMountReport{}, access.ErrConflict
		}
		v.Kind, v.Root = p.dirs[i].Kind, p.dirs[i].Root
	}
	err = s.Run(ctx, "ssh.directory_result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != p.actor {
			return access.ErrDenied
		}
		return s.snapshotGuard(ctx, tx, p)
	})
	if err != nil {
		return api.SSHMountReport{}, err
	}
	return api.SSHMountReport{ObservedAt: s.Bus.Now().UnixMilli(), Directories: rows}, nil
}
