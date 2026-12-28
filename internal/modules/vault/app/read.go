// Package app manages credential versions, never returning a plaintext to
// a controller, projection, job payload or log.
package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

const (
	manage     = "vault.manage"
	use        = "vault.use"
	KeyPurpose = "vault/credentials/aes-256-gcm"
)

type Service struct {
	access.Runtime
	box       cipher.AEAD
	Consumers map[string]func(context.Context, *sql.Tx, access.Subject, api.Credential, bool, *api.VaultUsage) error
	Checks    map[string]func(context.Context, api.VaultLocation) (string, error)
}

func New(rt access.Runtime, key []byte) (*Service, error) {
	if len(key) != 32 {
		return nil, access.ErrInvalid
	}
	c, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	box, err := cipher.NewGCMWithRandomNonce(c)
	if err != nil {
		return nil, err
	}
	return &Service{Runtime: rt, box: box}, nil
}

func (s *Service) List(ctx context.Context) ([]api.Credential, error) {
	out := []api.Credential{}
	err := s.Run(ctx, "vault.list", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		rows, err := tx.QueryContext(ctx, `SELECT c.id,c.name,c.purpose,c.version,c.revision,c.state,
 (SELECT count(*) FROM vault_references r WHERE r.space_id=c.space_id
 AND r.credential_id=c.id AND r.version=c.version AND r.revoked_at IS NULL)
 FROM vault_credentials c WHERE c.space_id=? ORDER BY c.name,c.id`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.Credential
			if err := rows.Scan(&v.ID, &v.Name, &v.Purpose, &v.Version, &v.Revision, &v.State, &v.ReferenceCount); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) Users(ctx context.Context) ([]api.Recipient, error) {
	var out []api.Recipient
	err := s.Run(ctx, "vault.recipients", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.Holders(ctx, tx, use)
		return err
	})
	return out, err
}

func get(ctx context.Context, tx *sql.Tx, space, id string) (api.Credential, error) {
	var v api.Credential
	err := tx.QueryRowContext(ctx, `SELECT id,name,purpose,version,revision,state FROM vault_credentials
 WHERE space_id=? AND id=?`, space, id).Scan(&v.ID, &v.Name, &v.Purpose, &v.Version, &v.Revision, &v.State)
	if errors.Is(err, sql.ErrNoRows) {
		return v, access.ErrDenied
	}
	return v, err
}

// The consumer projection is always restricted by immutable space and either
// an authorized credential or the exact requesting member.
func references(ctx context.Context, tx *sql.Tx, space, id, member string, revision int64, withNames bool) ([]api.VaultReference, error) {
	rows, err := tx.QueryContext(ctx, `SELECT r.id,c.id,c.purpose,r.version,r.kind,r.target,r.member_id,
 CASE WHEN ? AND r.revoked_at IS NULL AND c.version=r.version AND c.state='active' THEN c.name ELSE '' END,
 CASE WHEN r.revoked_at IS NOT NULL THEN 'revoked' WHEN c.version<>r.version THEN 'rotated' ELSE c.state END
 FROM vault_references r JOIN vault_credentials c ON c.space_id=r.space_id AND c.id=r.credential_id
 WHERE r.space_id=? AND ((r.credential_id=? AND ?='') OR (r.member_id=? AND r.member_revision=?)) ORDER BY r.id`, withNames, space, id, member, member, revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []api.VaultReference{}
	for rows.Next() {
		var r api.VaultReference
		if err := rows.Scan(&r.ReferenceID, &r.CredentialID, &r.Purpose, &r.Version, &r.Kind, &r.Target, &r.MemberID, &r.CredentialName, &r.State); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (s *Service) References(ctx context.Context) ([]api.VaultReference, error) {
	var list []api.VaultReference
	err := s.Run(ctx, "vault.references", use, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		// A use grant alone never reveals credential names. Keep the
		// existing member projection, including its immutable revision.
		withNames := s.Check(ctx, tx, manage) == nil
		list, err = references(ctx, tx, a.Space, "", a.Member, a.MemberRevision, withNames)
		return err
	})
	return list, err
}

func versions(ctx context.Context, tx *sql.Tx, space, id string) ([]api.VaultVersion, error) {
	rows, err := tx.QueryContext(ctx, "SELECT version,created_at FROM vault_versions WHERE space_id=? AND credential_id=? ORDER BY version DESC", space, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []api.VaultVersion{}
	for rows.Next() {
		var v api.VaultVersion
		if err := rows.Scan(&v.Version, &v.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}
