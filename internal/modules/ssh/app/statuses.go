package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Read an authorized inventory and the space's bindings once. This is a
// historical status only. Never contact hosts or resolve credentials here.
func (s *Service) Statuses(ctx context.Context) ([]api.SSHStatus, error) {
	out := []api.SSHStatus{}
	err := s.Run(ctx, "ssh.statuses", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		read, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		see, err := s.ScopeFilter(ctx, tx, "ssh.read")
		if err != nil {
			return err
		}
		collect, err := s.ScopeFilter(ctx, tx, "ssh.collect")
		if errors.Is(err, access.ErrDenied) {
			collect = func(api.Scope) bool { return false }
		} else if err != nil {
			return err
		}
		list, err := s.Inventory(ctx, tx, a.Space)
		if err != nil {
			return err
		}
		index := map[string]int{}
		show := map[string]bool{}
		for _, n := range list {
			if n.Kind != "server" || !read(nodes.Scope(n)) || !see(nodes.Scope(n)) {
				continue
			}
			index[n.ID] = len(out)
			show[n.ID] = collect(nodes.Scope(n))
			out = append(out, api.SSHStatus{NodeID: n.ID, NodeRevision: n.Revision, State: "unconfigured"})
		}
		if len(out) == 0 {
			return nil
		}
		current, err := s.Vault.ConnectionVersions(ctx, tx, a.Space, "")
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT node_id,binding,probe_status,probed_at,collection_status,attempted_at,sampled_at
 FROM ssh_bindings WHERE space_id=?`, a.Space)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, status string
			var data []byte
			var at int64
			var c api.SSHCollection
			if err := rows.Scan(&id, &data, &status, &at, &c.Status, &c.AttemptedAt, &c.SampledAt); err != nil {
				return err
			}
			i, ok := index[id]
			if !ok {
				continue
			}
			var b api.SSHBinding
			if err := json.Unmarshal(data, &b); err != nil {
				return err
			}
			if b.NodeID != id || b.NodeRevision != out[i].NodeRevision {
				out[i].State = "stale"
				continue
			}
			if current[b.CredentialID] != b.Version {
				out[i].State = "credential_expired"
				if b.State == "changed" {
					out[i].State = "changed"
				}
				continue
			}
			out[i].State, out[i].ProbeStatus, out[i].ProbedAt = b.State, status, at
			if show[id] && b.State == "trusted" {
				out[i].Collection = s.summary(c)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
