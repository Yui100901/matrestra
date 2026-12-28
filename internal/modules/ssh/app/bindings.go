package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strconv"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

type Vault interface {
	ConnectionVersions(context.Context, *sql.Tx, string, string) (map[string]int64, error)
	Resolve(context.Context, *sql.Tx, access.Subject, string, api.VaultUse) (api.VaultUse, error)
	WithConsumer(context.Context, access.Subject, string, api.VaultUse, func(context.Context, *sql.Tx) error, func([]byte) error) error
}
type Service struct {
	MountProjects       func(context.Context, *sql.Tx, access.Subject, api.SSHBinding) (contract.MountSources, error)
	MountEngine         func() MountEngine
	CheckLocation       func(context.Context, *sql.Tx, access.Subject, api.RuntimeLocation, string, string) error
	InspectionGroup     func(context.Context, *sql.Tx, access.Subject, string) (api.NodeGroup, error)
	MaintenanceTasks    func(context.Context, *sql.Tx, access.Subject, map[string]api.SSHRef, int64, int64) ([]api.SSHMaintenanceTask, error)
	MaintenanceDelivery func(context.Context, *sql.Tx, access.Subject, map[string]api.SSHBinding, int64, int64) ([]api.SSHMaintenanceWork, error)
	MaintenanceOptions  func(context.Context, *sql.Tx, access.Subject, map[string]api.SSHRef) ([]api.SSHMaintenanceMatch, error)
	MaintenanceTarget   func(context.Context, *sql.Tx, access.Subject, api.SSHRef, api.ServiceRef) error
	OpsRoot             func(context.Context, *sql.Tx, access.Subject, string) (string, error)
	Protected           []hostpolicy.Host
	access.Runtime
	Resolve   func(context.Context, *sql.Tx, string, string) (api.NodeDetail, error)
	Inventory func(context.Context, *sql.Tx, string) ([]api.Node, error)
	Vault     Vault
}

func address(n api.NodeDetail, id string) string {
	for _, e := range n.Endpoints {
		if e.ID == id && e.Transport == "ssh" {
			return net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
		}
	}
	return ""
}

func (s *Service) load(ctx context.Context, tx *sql.Tx, a access.Subject, id, point string) (api.NodeDetail, api.SSHBinding, error) {
	var b api.SSHBinding
	n, err := s.Resolve(ctx, tx, a.Space, id)
	if err != nil {
		return n, b, err
	}
	if n.Kind != "server" {
		return n, b, access.ErrDenied
	}
	for _, p := range []string{"nodes.read", "ssh.read", point} {
		if err = s.Background(ctx, tx, a, p, nodes.Scope(n.Node)); err != nil {
			return n, b, err
		}
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT binding FROM ssh_bindings WHERE space_id=? AND node_id=?", a.Space, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return n, api.SSHBinding{SSHRef: api.SSHRef{NodeID: id, NodeRevision: n.Revision}, State: "unconfigured"}, nil
	}
	if err != nil {
		return n, b, err
	}
	if err = json.Unmarshal(raw, &b); err != nil {
		return n, b, err
	}
	if b.NodeRevision != n.Revision || b.Address != address(n, b.EndpointID) {
		b.State = "stale"
	}
	return n, b, nil
}

func (s *Service) Detail(ctx context.Context, in api.NodeRef) (api.SSHDetail, error) {
	out := api.SSHDetail{History: []api.SSHVerification{}, Probes: []api.SSHProbeRecord{}}
	err := s.Run(ctx, "ssh.detail", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		n, b, err := s.load(ctx, tx, a, in.ID, "ssh.read")
		if err != nil {
			return err
		}
		out.Binding = b
		// A historical probe is neither a live connection nor an authorization
		// to reconnect. Never attribute a result to a different node revision.
		if b.Revision > 0 && b.State != "stale" {
			current, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, b.CredentialID)
			if err != nil {
				return err
			}
			out.StaleCredential = current[b.CredentialID] != b.Version
			if !out.StaleCredential {
				_, err = s.reference(ctx, tx, a, b)
				if err != nil && !errors.Is(err, access.ErrDenied) {
					return err
				}
				out.ReferenceReady = err == nil
			}
		}
		if b.Revision > 0 && b.State != "stale" && !out.StaleCredential {
			records, err := probeRecords(ctx, tx, a.Space, b.SSHRef)
			if err != nil {
				return err
			}
			for _, record := range records {
				out.Probes = append(out.Probes, api.SSHProbeRecord{At: record.At, Status: record.Status})
			}
			if len(out.Probes) != 0 {
				out.ProbeStatus, out.ProbedAt = out.Probes[0].Status, out.Probes[0].At
			}
		}
		out.Actions = []string{}
		for _, point := range []string{"ssh.observe", "ssh.probe", "ssh.trust", "ssh.manage", "ssh.use", "ssh.collect"} {
			if err := s.Background(ctx, tx, a, point, nodes.Scope(n.Node)); err == nil {
				out.Actions = append(out.Actions, point)
				if point == "ssh.collect" && b.State == "trusted" && !out.StaleCredential {
					if err := s.readSample(ctx, tx, a, &out); err != nil {
						return err
					}
					if err := s.probeSamples(ctx, tx, a.Space, &out); err != nil {
						return err
					}
				}
			} else if !errors.Is(err, access.ErrDenied) {
				return err
			}
		}
		rows, err := tx.QueryContext(ctx, "SELECT record FROM ssh_verifications WHERE space_id=? AND node_id=? ORDER BY revision DESC LIMIT 50", a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.SSHVerification
			var data []byte
			if err := rows.Scan(&data); err != nil {
				return err
			}
			if err := json.Unmarshal(data, &v); err != nil {
				return err
			}
			out.History = append(out.History, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.SSHDetail{}, err
	}
	return out, nil
}

func (s *Service) persist(ctx context.Context, tx *sql.Tx, a access.Subject, action string, old, b api.SSHBinding) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	record, err := json.Marshal(api.SSHVerification{At: s.Bus.Now().UnixMilli(), Actor: a.Member, Event: action, Identity: b.Observed, Prior: old.Trusted, Revision: b.Revision})
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO ssh_bindings(space_id,node_id,revision,binding) VALUES(?,?,?,?)
 ON CONFLICT(space_id,node_id) DO UPDATE SET revision=excluded.revision,binding=excluded.binding,
 probe_status='',probed_at=0,probe_previous=NULL,collection_id='',collection_status='',attempted_at=0,sampled_at=0,sample=NULL,
 metric_interface='',metric_interface_revision=0
 WHERE ssh_bindings.revision=excluded.revision-1`, a.Space, b.NodeID, b.Revision, raw)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO ssh_verifications(space_id,node_id,revision,record) VALUES(?,?,?,?)", a.Space, b.NodeID, b.Revision, record); err != nil {
		return err
	}
	if old.Revision > 0 {
		if err := clearMetrics(ctx, tx, a.Space, b.NodeID); err != nil {
			return err
		}
	}
	return s.Audit(ctx, tx, a, "ssh."+action, b.NodeID)
}

type decision struct {
	Change        api.SSHChange
	Before, After api.SSHBinding
	Reference     api.VaultUse
}

func (d decision) initial() bool {
	return d.Change.Action == "configure" && d.Before.State == "unconfigured" && d.Before.Revision == 0
}

func (d decision) impactOnly() bool {
	switch d.Change.Action {
	case "configure":
		return !d.initial()
	case "trust":
		return d.Before.State == "pending" &&
			(d.Before.Trusted.Fingerprint == "" || d.Before.Trusted == d.After.Trusted)
	}
	return false
}

var login = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)

func (s *Service) reference(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding) (api.VaultUse, error) {
	return s.Vault.Resolve(ctx, tx, a, b.CredentialID, api.VaultUse{Purpose: "connection", Kind: "connection", Target: b.EndpointID, Version: b.Version})
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.SSHChange) (decision, error) {
	d := decision{Change: c}
	point := "ssh.manage"
	if c.Action == "trust" {
		point = "ssh.trust"
	}
	n, b, err := s.load(ctx, tx, a, c.NodeID, point)
	if err != nil {
		return d, err
	}
	if c.NodeRevision != n.Revision || c.Revision != b.Revision {
		return d, access.ErrConflict
	}
	d.Before = b
	switch c.Action {
	case "configure":
		cfg := c.Config
		addr := address(n, cfg.EndpointID)
		if addr == "" || !login.MatchString(cfg.User) || (cfg.Method != "key" && cfg.Method != "password") || cfg.CredentialID == "" || cfg.Version <= 0 || c.Identity != (api.SSHIdentity{}) {
			return d, access.ErrInvalid
		}
		if b.State != "stale" && b.SSHConfig == cfg && b.Address == addr {
			return d, access.ErrConflict
		}
		if b.State == "stale" || b.EndpointID != cfg.EndpointID || b.Address != addr {
			// Keep the previous pin for comparison only. A changed endpoint
			// must not turn key replacement into first-time verification.
			b = api.SSHBinding{SSHRef: c.SSHRef, State: "unverified", Trusted: b.Trusted}
		}
		b.Address, b.SSHConfig = addr, cfg
		d.Reference, err = s.reference(ctx, tx, a, b)
		if err != nil {
			return d, err
		}
		if b == d.Before {
			return d, access.ErrConflict
		}
	case "trust":
		if c.Config != (api.SSHConfig{}) || b.State != "pending" && b.State != "changed" || b.Observed != c.Identity || c.Identity.Fingerprint == "" {
			return d, access.ErrConflict
		}
		b.Trusted, b.State = b.Observed, "trusted"
	default:
		return d, access.ErrInvalid
	}
	b.Revision++
	d.After = b
	return d, nil
}

func (s *Service) Review(ctx context.Context, in api.SSHReview) (api.Ticket, error) {
	var plan decision
	err := s.Run(ctx, "ssh.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		plan, err = s.inspect(ctx, tx, a, in.Change)
		return err
	})
	if err != nil {
		return api.Ticket{}, err
	}
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		d, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		if d != plan {
			return nil, access.ErrConflict
		}
		return d, nil
	}
	if plan.impactOnly() {
		return s.Acknowledge(ctx, "ssh.change", "", inspect)
	}
	// Older clients may still request an identity ticket for first setup.
	return s.Confirm(ctx, in.Proof, "ssh.change", "", inspect)
}

func (s *Service) Apply(ctx context.Context, in api.SSHApply) (api.SSHBinding, error) {
	var out api.SSHBinding
	err := s.Run(ctx, "ssh.change", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		d, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return err
		}
		if d.impactOnly() {
			err = s.ConsumeImpact(ctx, tx, in.Token, "ssh.change", d)
		} else if !d.initial() || in.Token != "" {
			err = s.Consume(ctx, tx, in.Token, "ssh.change", d)
		}
		if err != nil {
			return err
		}
		out = d.After
		return s.persist(ctx, tx, a, in.Change.Action, d.Before, out)
	})
	if err != nil {
		return api.SSHBinding{}, err
	}
	return out, nil
}
