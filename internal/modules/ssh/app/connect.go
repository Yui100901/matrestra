package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) observed(ctx context.Context, tx *sql.Tx, a access.Subject, old api.SSHBinding, seen transport.Identity) (api.SSHBinding, error) {
	b := old
	b.Observed = api.SSHIdentity(seen)
	switch {
	case b.Trusted.Fingerprint == "":
		b.State = "pending"
	case b.Observed != b.Trusted || old.State == "changed":
		b.State = "changed"
	case old.State == "unverified" || old.State == "pending":
		// Reconfiguring a moved endpoint invalidates trust even if the
		// observed fingerprint still matches the historical pin.
		b.State = "pending"
	default:
		b.State = "trusted"
	}
	b.Revision++
	return b, s.persist(ctx, tx, a, "observe", old, b)
}

func (s *Service) Observe(ctx context.Context, in api.SSHRef) (api.SSHResult, error) {
	var actor access.Subject
	var old api.SSHBinding
	err := s.Run(ctx, "ssh.observe", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, b, err := s.load(ctx, tx, a, in.NodeID, "ssh.observe")
		if err != nil {
			return err
		}
		if b.SSHRef != in || b.State == "stale" || b.Address == "" {
			return access.ErrConflict
		}
		actor, old = a, b
		return s.Audit(ctx, tx, a, "ssh.observe_start", in.NodeID)
	})
	if err != nil {
		return api.SSHResult{}, err
	}
	seen, observeErr := transport.Observe(ctx, old.Address)
	var out api.SSHResult
	err = s.Run(ctx, "ssh.observed", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, b, err := s.load(ctx, tx, a, in.NodeID, "ssh.observe")
		if err != nil {
			return err
		}
		if b != old || a != actor {
			return access.ErrConflict
		}
		if observeErr != nil {
			out = api.SSHResult{Binding: b, Status: "unreachable"}
			return s.Audit(ctx, tx, a, "ssh.unreachable", b.NodeID)
		}
		out.Binding, err = s.observed(ctx, tx, a, b, seen)
		out.Status = out.Binding.State
		return err
	})
	if err != nil {
		return api.SSHResult{}, err
	}
	return out, nil
}

func (s *Service) freeze(ctx context.Context, tx *sql.Tx, a access.Subject, id, point string) (contract.Target, error) {
	t, _, err := s.assess(ctx, tx, a, id, point)
	return t, err
}

// Candidate exposes only a coarse exclusion reason to the host adapter.
// It uses the same admission checks as Freeze and never dials the target.
func (s *Service) Candidate(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, string, error) {
	return s.assess(ctx, tx, a, id, "ssh.use")
}

func (s *Service) trusted(ctx context.Context, tx *sql.Tx, a access.Subject, id, point string) (api.SSHBinding, string, error) {
	_, b, err := s.load(ctx, tx, a, id, point)
	if err != nil {
		return api.SSHBinding{}, "permission", err
	}
	if b.State == "unconfigured" {
		return api.SSHBinding{}, "unconfigured", access.ErrConflict
	}
	if b.State != "trusted" || b.Trusted.Fingerprint == "" || b.Trusted != b.Observed {
		return api.SSHBinding{}, "untrusted", access.ErrConflict
	}
	return b, "", nil
}

// TrustedBinding checks a recorded host for reconciliation only. It does
// not resolve credentials or supply a Target suitable for Connect.
func (s *Service) TrustedBinding(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (api.SSHBinding, error) {
	b, _, err := s.trusted(ctx, tx, a, id, "ssh.use")
	return b, err
}

func (s *Service) assess(ctx context.Context, tx *sql.Tx, a access.Subject, id, point string) (contract.Target, string, error) {
	var t contract.Target
	b, reason, err := s.trusted(ctx, tx, a, id, point)
	if err != nil {
		return t, reason, err
	}
	t.Binding = b
	t.Reference, err = s.reference(ctx, tx, a, b)
	if err != nil {
		return t, "credential", err
	}
	return t, "", nil
}

// Freeze is for host adapters only. The caller must separately admit its
// operation. Read and probe never confer ssh.use.
func (s *Service) Freeze(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, error) {
	return s.freeze(ctx, tx, a, id, "ssh.use")
}

func (s *Service) connect(ctx context.Context, a access.Subject, t contract.Target, point string, authorize func(context.Context, *sql.Tx) error, do func(*ssh.Client) error) (api.SSHBinding, error) {
	b := t.Binding
	if authorize == nil || do == nil {
		return b, access.ErrInvalid
	}
	validate := func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.freeze(ctx, tx, a, b.NodeID, point)
		if err != nil {
			return err
		}
		if live != t {
			return access.ErrConflict
		}
		return authorize(ctx, tx)
	}
	var seen transport.Identity
	err := s.Vault.WithConsumer(ctx, a, b.CredentialID, t.Reference, validate, func(secret []byte) error {
		target := transport.Target{Address: b.Address, User: b.User, Method: b.Method, Trusted: transport.Identity(b.Trusted)}
		var err error
		seen, err = transport.Connect(ctx, target, secret, func(c *ssh.Client) error {
			// Authentication may take time. Recheck immediately before the effect.
			if err := s.Bus.DB.Write(ctx, validate); err != nil {
				return err
			}
			return do(c)
		})
		return err
	})
	if errors.Is(err, transport.ErrHost) && seen.Fingerprint != "" {
		// A race with another configuration must never overwrite a new pin.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if updateErr := s.Bus.DB.Write(saveCtx, func(ctx context.Context, tx *sql.Tx) error {
			_, live, err := s.load(ctx, tx, a, b.NodeID, point)
			if err != nil {
				return err
			}
			if live != b {
				return access.ErrConflict
			}
			b, err = s.observed(ctx, tx, a, b, seen)
			return err
		}); updateErr != nil {
			return api.SSHBinding{}, updateErr
		}
	}
	return b, err
}

// Connect accepts a host-supplied, operation-specific guard and callback.
// The API never exposes a general connection, command or session.
func (s *Service) Connect(ctx context.Context, a access.Subject, t contract.Target, authorize func(context.Context, *sql.Tx) error, do func(*ssh.Client) error) error {
	_, err := s.connect(ctx, a, t, "ssh.use", authorize, do)
	return err
}

const probeLimit = 20

// Keep the persisted schema independent from the optional measurements
// joined into api.SSHProbeRecord under a separate read permission.
type probeOutcome struct {
	At     int64  `json:"at"`
	Status string `json:"status"`
}

// The last result is also the existing, indexed-by-binding summary. Store
// only its predecessors in probe_previous, newest first, for this revision.
func probeRecords(ctx context.Context, tx *sql.Tx, space string, ref api.SSHRef) ([]probeOutcome, error) {
	var latest probeOutcome
	var data []byte
	if err := tx.QueryRowContext(ctx, `SELECT probe_status,probed_at,probe_previous FROM ssh_bindings
 WHERE space_id=? AND node_id=? AND revision=?`, space, ref.NodeID, ref.Revision).Scan(&latest.Status, &latest.At, &data); err != nil {
		return nil, err
	}
	if latest.Status == "" {
		return nil, nil
	}
	var previous []probeOutcome
	if len(data) != 0 {
		if err := json.Unmarshal(data, &previous); err != nil {
			return nil, err
		}
	}
	return append([]probeOutcome{latest}, previous[:min(len(previous), probeLimit-1)]...), nil
}

func (s *Service) Probe(ctx context.Context, in api.SSHRef) (api.SSHResult, error) {
	var actor access.Subject
	var t contract.Target
	err := s.Run(ctx, "ssh.probe", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		actor = a
		t, err = s.freeze(ctx, tx, a, in.NodeID, "ssh.probe")
		if err != nil {
			return err
		}
		if t.Binding.SSHRef != in {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "ssh.probe_start", in.NodeID)
	})
	if err != nil {
		return api.SSHResult{}, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	b, probeErr := s.connect(probeCtx, actor, t, "ssh.probe", func(ctx context.Context, tx *sql.Tx) error {
		return s.Check(ctx, tx, "vault.use")
	}, transport.KeepAlive)
	status := "connected"
	switch {
	case errors.Is(probeErr, transport.ErrHost):
		status = "changed"
	case errors.Is(probeErr, transport.ErrAuth):
		status = "authentication_failed"
	case errors.Is(probeErr, transport.ErrNetwork), errors.Is(probeErr, context.DeadlineExceeded):
		status = "unreachable"
	case probeErr != nil:
		return api.SSHResult{}, probeErr
	}
	err = s.Run(ctx, "ssh.probe_result", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		_, live, err := s.load(ctx, tx, a, in.NodeID, "ssh.probe")
		if err != nil {
			return err
		}
		if live != b || a != actor {
			return access.ErrConflict
		}
		if _, err = s.Vault.Resolve(ctx, tx, a, b.CredentialID, t.Reference); err != nil {
			return err
		}
		// Store no credentials, error text or peer data. This write is in the
		// same transaction as the final permission check and audit record.
		records, err := probeRecords(ctx, tx, a.Space, b.SSHRef)
		if err != nil {
			return err
		}
		previous, err := json.Marshal(records[:min(len(records), probeLimit-1)])
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE ssh_bindings SET probe_status=?,probed_at=?,probe_previous=?
 WHERE space_id=? AND node_id=? AND revision=?`, status, s.Bus.Now().UnixMilli(), previous, a.Space, b.NodeID, b.Revision)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "ssh."+status, b.NodeID)
	})
	if err != nil {
		return api.SSHResult{}, err
	}
	return api.SSHResult{Status: status, Binding: b}, nil
}
