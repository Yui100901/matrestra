package hostpolicy

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/platform/denial"
)

// Role binds the selected node to a verified SSH identity. A non-empty
// stage enables deployment. An empty NodeID denotes a host-managed rule.
type Role struct {
	Host
	NodeID string
	Build  bool
}

func (v Role) valid() bool {
	if v.NodeID == "" || v.Revision < 1 || !validIdentity(v.Space, v.Fingerprint, v.User) {
		return false
	}
	if v.Stage == "" {
		return v.Build && v.Root == "" && v.Probe == ""
	}
	return validHost(v.Host) && (!v.Build || v.Stage == "test")
}

func (v Role) compatible(other Role) bool {
	if v.Fingerprint != other.Fingerprint {
		return true
	}
	// A managed deployment policy has one owner, even across spaces.
	// This prevents an alias weakening an existing production classification.
	if v.Stage != "" && other.Stage != "" {
		return false
	}
	if v.Build && other.Stage != "" && !sharesBuilder(other.Host, Builder{Space: v.Space, Fingerprint: v.Fingerprint, User: v.User}) {
		return false
	}
	if other.Build && v.Stage != "" && !sharesBuilder(v.Host, Builder{Space: other.Space, Fingerprint: other.Fingerprint, User: other.User}) {
		return false
	}
	return true
}

func List(ctx context.Context, tx *sql.Tx, space string) ([]Role, error) {
	return query(ctx, tx, "space_id=?", space)
}

func query(ctx context.Context, tx *sql.Tx, where, key string) ([]Role, error) {
	rows, err := tx.QueryContext(ctx, `SELECT space_id,node_id,fingerprint,ssh_user,build,stage,root_path,probe,revision
 FROM platform_host_roles WHERE `+where+` ORDER BY node_id`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		var r Role
		if err = rows.Scan(&r.Space, &r.NodeID, &r.Fingerprint, &r.User, &r.Build, &r.Stage, &r.Root, &r.Probe, &r.Revision); err != nil {
			return nil, err
		}
		if !r.valid() {
			return nil, denial.ErrDenied
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Check each transaction against all aliases of this host, including any
// environment policies introduced since the last console update.
func Resolve(ctx context.Context, tx *sql.Tx, installed []Role, space, node, pin, user string) (bool, Host, error) {
	roles, err := query(ctx, tx, "fingerprint=?", pin)
	if err != nil {
		return false, Host{}, err
	}
	var build bool
	var dest Host
	for _, r := range roles {
		for _, old := range installed {
			if !r.compatible(old) {
				return false, Host{}, denial.ErrDenied
			}
		}
		if r.Space == space && r.NodeID == node && r.User == user {
			build = r.Build
			if r.Stage != "" {
				dest = r.Host
			}
		}
	}
	for _, r := range installed {
		if r.Space == space && r.Fingerprint == pin && r.User == user {
			build = build || r.Build
			if r.Stage != "" {
				dest = r.Host
			}
		}
	}
	return build, dest, nil
}

func Save(ctx context.Context, tx *sql.Tx, installed []Role, r Role) error {
	if !r.valid() {
		return denial.ErrInvalid
	}
	roles, err := query(ctx, tx, "fingerprint=?", r.Fingerprint)
	if err != nil {
		return err
	}
	for _, other := range append(roles, installed...) {
		if other.Space == r.Space && other.NodeID == r.NodeID {
			// Toggling only the build role doesn't change an existing
			// deployment policy and shouldn't invalidate its targets.
			prior := other.Host
			prior.Revision = r.Revision
			if prior == r.Host {
				r.Revision = other.Revision
			}
			continue
		}
		if !r.compatible(other) {
			return denial.ErrConflict
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO platform_host_roles(space_id,node_id,fingerprint,ssh_user,build,stage,root_path,probe,revision) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,node_id) DO UPDATE SET fingerprint=excluded.fingerprint,ssh_user=excluded.ssh_user,build=excluded.build,
 stage=excluded.stage,root_path=excluded.root_path,probe=excluded.probe,revision=excluded.revision`,
		r.Space, r.NodeID, r.Fingerprint, r.User, r.Build, r.Stage, r.Root, r.Probe, r.Revision)
	return err
}

func Remove(ctx context.Context, tx *sql.Tx, space, node string) error {
	result, err := tx.ExecContext(ctx, "DELETE FROM platform_host_roles WHERE space_id=? AND node_id=?", space, node)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return denial.ErrConflict
	}
	return nil
}

func CheckOperation(ctx context.Context, tx *sql.Tx, hosts []Host, pin, kind string) error {
	if !AllowsOperation(hosts, pin, kind) {
		return denial.ErrDenied
	}
	if kind == "read" {
		return nil
	}
	var protected bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM platform_host_roles WHERE fingerprint=? AND stage='production')", pin).Scan(&protected); err != nil {
		return err
	}
	if protected {
		return denial.ErrDenied
	}
	return nil
}
