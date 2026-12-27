package app

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// ConnectionVersions is for the host's connection adapter only. Historical
// status must expire on rotation or suspension even for a read-only viewer.
// This is not an authorization check. Use Resolve again for each operation.
func (s *Service) ConnectionVersions(ctx context.Context, tx *sql.Tx, space, credential string) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,version FROM vault_credentials
 WHERE space_id=? AND purpose='connection' AND state='active' AND (?='' OR id=?)`, space, credential, credential)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	current := map[string]int64{}
	for rows.Next() {
		var id string
		var version int64
		if err := rows.Scan(&id, &version); err != nil {
			return nil, err
		}
		current[id] = version
	}
	return current, rows.Err()
}

// Resolve returns one live consumer reference for the recorded actor. A
// reference granted to the person configuring a module never transfers.
func (s *Service) Resolve(ctx context.Context, tx *sql.Tx, a access.Subject, credential string, in api.VaultUse) (api.VaultUse, error) {
	if err := s.BackgroundSpace(ctx, tx, a, use); err != nil {
		return api.VaultUse{}, err
	}
	err := tx.QueryRowContext(ctx, `SELECT r.id FROM vault_references r
 JOIN vault_credentials c ON c.space_id=r.space_id AND c.id=r.credential_id AND c.version=r.version
 WHERE r.space_id=? AND r.member_id=? AND r.member_revision=? AND r.revoked_at IS NULL
 AND r.kind=? AND r.target=? AND r.version=? AND c.purpose=? AND c.state='active' AND c.id=?
 AND (?='' OR r.id=?) ORDER BY r.id LIMIT 1`, a.Space, a.Member, a.MemberRevision, in.Kind, in.Target, in.Version, in.Purpose, credential, in.ReferenceID, in.ReferenceID).Scan(&in.ReferenceID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.VaultUse{}, access.ErrDenied
	}
	return in, err
}

// WithConsumer is available only to trusted host adapters. Validate the
// operation and the exact reference in one write, commit its audit, then
// release the writer before any external I/O. Never cache or return the bytes.
func (s *Service) WithConsumer(ctx context.Context, a access.Subject, credential string, in api.VaultUse, validate func(context.Context, *sql.Tx) error, do func([]byte) error) error {
	if validate == nil || do == nil || in.ReferenceID == "" {
		return access.ErrInvalid
	}
	var secret []byte
	defer func() { clear(secret) }()
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := validate(ctx, tx); err != nil {
			return err
		}
		if _, err := s.Resolve(ctx, tx, a, credential, in); err != nil {
			return err
		}
		var sealed []byte
		if err := tx.QueryRowContext(ctx, `SELECT ciphertext FROM vault_versions WHERE space_id=? AND credential_id=? AND version=?`, a.Space, credential, in.Version).Scan(&sealed); err != nil {
			return err
		}
		var err error
		secret, err = s.box.Open(nil, nil, sealed, associated(a.Space, api.Credential{ID: credential, Version: in.Version, Purpose: in.Purpose}))
		if err != nil || len(secret) == 0 {
			return access.ErrDenied
		}
		return s.Audit(ctx, tx, a, "vault.use", in.ReferenceID)
	})
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return do(secret)
}

// ModelReference resolves the current person's single active binding. Reject
// ambiguity instead of selecting a credential by insertion order.
func (s *Service) ModelReference(ctx context.Context, tx *sql.Tx, a access.Subject, target string) (api.VaultReference, error) {
	if err := s.BackgroundSpace(ctx, tx, a, use); err != nil {
		return api.VaultReference{}, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.credential_id,r.version FROM vault_references r
 JOIN vault_credentials c ON c.space_id=r.space_id AND c.id=r.credential_id AND c.version=r.version
 WHERE r.space_id=? AND r.member_id=? AND r.member_revision=? AND r.revoked_at IS NULL
 AND r.kind='connection' AND r.target=? AND c.purpose='model' AND c.state='active' LIMIT 2`, a.Space, a.Member, a.MemberRevision, target)
	if err != nil {
		return api.VaultReference{}, err
	}
	defer rows.Close()
	ref := api.VaultReference{VaultUse: api.VaultUse{Target: target, Kind: "connection", Purpose: "model"}, MemberID: a.Member, State: "active"}
	for rows.Next() {
		if ref.ReferenceID != "" {
			return api.VaultReference{}, access.ErrDenied
		}
		if err = rows.Scan(&ref.ReferenceID, &ref.CredentialID, &ref.Version); err != nil {
			return api.VaultReference{}, err
		}
	}
	if err = rows.Err(); err != nil {
		return api.VaultReference{}, err
	}
	if ref.ReferenceID == "" {
		return api.VaultReference{}, access.ErrDenied
	}
	return ref, nil
}
