package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

// CredentialConsumers deliberately omits probe history: those records have
// no actor identity and could reveal another operator's activity.
func (s *Service) CredentialConsumers(ctx context.Context, tx *sql.Tx, a access.Subject, v api.Credential, _ bool, out *api.VaultUsage) error {
	if v.Purpose != "connection" {
		return nil
	}
	out.Sources = append(out.Sources, "ssh")
	rows, err := tx.QueryContext(ctx, `SELECT node_id FROM ssh_bindings WHERE space_id=?
        AND json_extract(CAST(binding AS TEXT),'$.credentialId')=? ORDER BY node_id`, a.Space, v.ID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	canUse := s.Check(ctx, tx, "vault.use") == nil
	for _, id := range ids {
		n, b, e := s.load(ctx, tx, a, id, "ssh.read")
		if e != nil || b.NodeID != id || b.CredentialID != v.ID {
			continue
		}
		row := api.VaultConsumer{VaultLocation: api.VaultLocation{Kind: "ssh", ID: id, Revision: b.Revision, NodeRevision: b.NodeRevision}, Name: sanitize.Redact(n.Name), Version: b.Version, State: b.State}
		if canUse && v.State == "active" && v.Version == b.Version {
			_, e = s.freeze(ctx, tx, a, id, "ssh.probe")
			row.CanVerify = e == nil
		}
		out.Current = append(out.Current, row)
	}
	return ctx.Err()
}

func (s *Service) VerifyCredentialConsumer(ctx context.Context, loc api.VaultLocation) (string, error) {
	result, err := s.Probe(ctx, api.SSHRef{NodeID: loc.ID, Revision: loc.Revision, NodeRevision: loc.NodeRevision})
	return result.Status, err
}
