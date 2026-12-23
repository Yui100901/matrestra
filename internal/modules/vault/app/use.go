package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// WithReference is for a trusted in-process adapter only. The adapter must
// validate its own consumer, perform bounded local work, never retain or
// serialize the bytes, and repeat this gate for each new operation.
func (s *Service) WithReference(ctx context.Context, in api.VaultUse, do func([]byte) error) error {
	if do == nil {
		return access.ErrInvalid
	}
	return s.Run(ctx, "vault.use", use, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var v api.Credential
		var sealed []byte
		err := tx.QueryRowContext(ctx, `SELECT c.id,c.version,c.purpose,v.ciphertext
 FROM vault_references r
 JOIN vault_credentials c ON c.space_id=r.space_id AND c.id=r.credential_id AND c.version=r.version
 JOIN vault_versions v ON v.space_id=c.space_id AND v.credential_id=c.id AND v.version=c.version
 WHERE r.space_id=? AND r.id=? AND r.member_id=? AND r.member_revision=? AND r.revoked_at IS NULL
 AND r.kind=? AND r.target=? AND r.version=? AND c.purpose=? AND c.state='active'`,
			a.Space, in.ReferenceID, a.Member, a.MemberRevision, in.Kind, in.Target, in.Version, in.Purpose).Scan(&v.ID, &v.Version, &v.Purpose, &sealed)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrDenied
		}
		if err != nil {
			return err
		}
		secret, err := s.box.Open(nil, nil, sealed, associated(a.Space, v))
		if err != nil {
			return access.ErrDenied
		}
		defer clear(secret)
		if err := do(secret); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "vault.use", in.ReferenceID)
	})
}

// Probe verifies a particular pinned version locally. No endpoint accepts
// arbitrary outbound addresses and no response carries secret-derived data.
func (s *Service) Probe(ctx context.Context, in api.VaultUse) error {
	return s.WithReference(ctx, in, func(secret []byte) error {
		if len(secret) == 0 {
			return access.ErrDenied
		}
		return nil
	})
}
