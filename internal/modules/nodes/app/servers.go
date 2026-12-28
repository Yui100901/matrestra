package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	"github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Return a server inventory in one query, including unconfigured servers.
// Resolving SSH or vault references is deliberately not required here.
func (s *Service) Servers(ctx context.Context) ([]api.Server, error) {
	out := []api.Server{}
	err := s.Run(ctx, "nodes.servers", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		allow, err := s.ScopeFilter(ctx, tx, "nodes.read")
		if err != nil {
			return err
		}
		out, err = ServersInTx(ctx, tx, a.Space, allow)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ServersInTx lets a caller compare a saved rule with the same inventory
// used by the server list while holding its own transaction and grants.
func ServersInTx(ctx context.Context, tx *sql.Tx, space string, allow access.Filter) ([]api.Server, error) {
	out := []api.Server{}
	rows, err := tx.QueryContext(ctx, `SELECT n.id,r.detail,coalesce(p.revision,0),coalesce(p.tags,'[]'),coalesce(p.description,'')
 FROM node_instances n JOIN node_types t ON t.space_id=n.space_id AND t.id=n.type_id
 JOIN node_revisions r ON r.space_id=n.space_id AND r.node_id=n.id AND r.revision=n.revision
 LEFT JOIN node_server_profiles p ON p.space_id=n.space_id AND p.node_id=n.id
 WHERE n.space_id=? AND n.retired=0 AND t.kind='server' ORDER BY n.name,n.id`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw, tags []byte
		var n api.NodeDetail
		var p api.ServerProfile
		if err := rows.Scan(&id, &raw, &p.Revision, &tags, &p.Description); err != nil {
			return nil, err
		}
		if !allow(contract.Scope(api.Node{ID: id, Kind: "server"})) {
			continue
		}
		if err := json.Unmarshal(raw, &n); err != nil {
			return nil, err
		}
		if n.ID != id || n.Kind != "server" || n.Retired {
			return nil, access.ErrConflict
		}
		if err := json.Unmarshal(tags, &p.Tags); err != nil {
			return nil, err
		}
		out = append(out, api.Server{Node: n.Node, Endpoints: n.Endpoints, Profile: p})
	}
	return out, rows.Err()
}

func (s *Service) SaveServer(ctx context.Context, in api.SaveServer) (api.Node, error) {
	if in.Change.Action == "profile" {
		var out api.Node
		err := s.Run(ctx, "nodes.server_profile", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
			n, err := Resolve(ctx, tx, a.Space, in.Change.ID)
			if err != nil {
				return err
			}
			if n.Kind != "server" || in.RequestID != "" || in.Token != "" {
				return access.ErrInvalid
			}
			if err := s.Demand(ctx, tx, "nodes.manage", contract.Scope(n.Node)); err != nil {
				return err
			}
			if n.Revision != in.Change.Revision {
				return access.ErrConflict
			}
			if err := writeServerProfile(ctx, tx, a.Space, n.ID, in.Profile); err != nil {
				return err
			}
			out = n.Node
			return s.Audit(ctx, tx, a, "nodes.server_profile", n.ID)
		})
		if err != nil {
			return api.Node{}, err
		}
		return out, nil
	}
	return s.save(ctx, in.SaveNode, &in.Profile)
}

func validDescription(text string) bool {
	return utf8.RuneCountInString(text) <= 500 &&
		strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }) < 0
}

func writeServerProfile(ctx context.Context, tx *sql.Tx, space, id string, p api.ServerProfile) error {
	if p.Revision < 0 || len(p.Tags) > 32 || !validDescription(p.Description) {
		return access.ErrInvalid
	}
	seen := map[string]bool{}
	tags := []string{}
	for _, tag := range p.Tags {
		tag = strings.TrimSpace(tag)
		k := strings.ToLower(tag)
		if !domain.Name(tag) || utf8.RuneCountInString(tag) > 48 || seen[k] {
			return access.ErrInvalid
		}
		seen[k] = true
		tags = append(tags, tag)
	}
	raw, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	var result sql.Result
	if p.Revision == 0 {
		result, err = tx.ExecContext(ctx, `INSERT INTO node_server_profiles(space_id,node_id,revision,tags,description)
 VALUES(?,?,1,?,?) ON CONFLICT DO NOTHING`, space, id, raw, strings.TrimSpace(p.Description))
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE node_server_profiles SET revision=revision+1,tags=?,description=?
 WHERE space_id=? AND node_id=? AND revision=?`, raw, strings.TrimSpace(p.Description), space, id, p.Revision)
	}
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}
