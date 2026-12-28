package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const gitObservationAction = "delivery.git_observe"

type observedGit struct {
	Request         api.GitObserve
	ProjectRevision int64
	Identity        gitstore.SSHIdentity
	Policy          gitstore.SSHPolicy
}

func gitAddress(in api.GitObserve) (gitstore.SSHAddress, error) {
	addr, err := gitstore.ParseSSH(in.URL)
	if err != nil || in.ProjectID == "" || in.Revision < 0 || !domain.Alias(in.Name) || tokenPrefix.MatchString(addr.User) {
		return gitstore.SSHAddress{}, access.ErrInvalid
	}
	return addr, nil
}

// ObserveGit deliberately aborts before authentication. The short-lived
// observation is bound to this session and to the proposed project source.
func (s *Service) ObserveGit(ctx context.Context, in api.GitObserve) (api.GitObservation, error) {
	addr, err := gitAddress(in)
	if err != nil {
		return api.GitObservation{}, err
	}
	if s.GitSSH == nil || s.GitSSH.Observe == nil {
		return api.GitObservation{}, access.ErrDenied
	}
	var actor access.Subject
	var revision int64
	var policy gitstore.SSHPolicy
	guard := func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		p, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.sources")
		if err != nil {
			return err
		}
		allowed, err := s.gitPolicy(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		if actor.Member != "" && (a != actor || p.Revision != revision || allowed != policy) {
			return access.ErrConflict
		}
		actor, revision, policy = a, p.Revision, allowed
		if _, reserved := s.Origins.Lookup(a.Space, in.Name); reserved {
			return access.ErrConflict
		}
		var current int64
		if err = tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT revision FROM delivery_settings WHERE space_id=?),0)", a.Space).Scan(&current); err != nil {
			return err
		}
		if current != in.Revision {
			return access.ErrConflict
		}
		return nil
	}
	if err = s.Run(ctx, gitObservationAction, "platform.modules", guard); err != nil {
		return api.GitObservation{}, err
	}
	identity, err := s.GitSSH.Observe(ctx, addr.Address, policy)
	if err != nil || identity.Algorithm == "" || identity.Fingerprint == "" || identity.Address == "" {
		return api.GitObservation{}, gitstore.ErrSource
	}
	ticket, err := s.Acknowledge(ctx, gitObservationAction, "platform.modules", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		if err := guard(ctx, tx, a); err != nil {
			return nil, err
		}
		return observedGit{in, revision, identity, policy}, nil
	})
	if err != nil {
		return api.GitObservation{}, err
	}
	return api.GitObservation{Algorithm: identity.Algorithm, Fingerprint: identity.Fingerprint, Address: identity.Address, Ticket: ticket}, nil
}

type gitAdmission struct {
	Actor           access.Subject
	ProjectRevision int64
	Origin          gitstore.Origin
	Use             api.VaultUse
}

func (s *Service) admitGit(ctx context.Context, tx *sql.Tx, a access.Subject, in api.GitConnect) (gitAdmission, error) {
	var v gitAdmission
	p, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.sources")
	if err != nil {
		return v, err
	}
	if err = s.Background(ctx, tx, a, "delivery.checkout", contract.Scope(in.ProjectID)); err != nil {
		return v, err
	}
	r, err := s.registry(ctx, tx, a.Space, in.ProjectID)
	if err != nil {
		return v, err
	}
	o, ok := r.Lookup(a.Space, in.Origin)
	if !ok || !o.AdmittedAddress() || (o.Username == "") != (in.CredentialID == "") {
		return v, access.ErrDenied
	}
	v = gitAdmission{Actor: a, ProjectRevision: p.Revision, Origin: o}
	if in.CredentialID != "" {
		v.Use, err = s.Vault.Resolve(ctx, tx, a, in.CredentialID, api.VaultUse{Purpose: "delivery", Kind: "job", Target: "git." + in.Origin, Version: in.Version})
	}
	return v, err
}

// No source definition, checkout or trigger is written during this check.
// Revalidate the exact origin and personal grant before releasing the key,
// and again before returning any remote ref names.
func (s *Service) ConnectGit(ctx context.Context, in api.GitConnect) (api.RepoBrowser, error) {
	if !gitstore.ValidConnect(in) {
		return api.RepoBrowser{}, access.ErrInvalid
	}
	var admitted gitAdmission
	err := s.Run(ctx, "delivery.git_connect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		admitted, err = s.admitGit(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return api.RepoBrowser{}, err
	}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.admitGit(ctx, tx, admitted.Actor, in)
		if err != nil {
			return err
		}
		if admitted != live {
			return access.ErrConflict
		}
		return nil
	}
	var out api.RepoBrowser
	check := func(secret []byte) error {
		r := gitstore.Registry{in.Origin: admitted.Origin}
		var err error
		out, err = r.Connect(ctx, admitted.Actor.Space, secret, in)
		return err
	}
	if in.CredentialID != "" {
		err = s.Vault.WithConsumer(ctx, admitted.Actor, in.CredentialID, admitted.Use, guard, check)
	} else {
		err = check(nil)
	}
	if err != nil {
		return api.RepoBrowser{}, err
	}
	err = s.Run(ctx, "delivery.git_connect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != admitted.Actor {
			return access.ErrDenied
		}
		return guard(ctx, tx)
	})
	if err != nil {
		return api.RepoBrowser{}, err
	}
	return out, nil
}
