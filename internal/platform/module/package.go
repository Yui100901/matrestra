package module

import (
	"context"
	"database/sql"
	"io/fs"
	"os"

	"github.com/Yui100901/matrestra/api"
)

// Bundle holds only the resources linked into this executable. The host
// installs an implementation through this seam, never via dynamic imports.
type Bundle struct {
	// Retainable permits offline removal of the implementation after draining.
	Retainable bool
	Manifest   []byte
	Migrations fs.FS
	Snapshot   *SnapshotFiles
	Page       []byte
	Objects    *ObjectProvider
	Space      *SpaceHooks
	// BeforeResume invalidates restored authority in the reconciliation transaction.
	BeforeResume func(context.Context, *sql.Tx) error
	// BeforeReinstall runs on the first activation of an archived revision.
	// A smaller package may have resumed a historical copy without this module.
	BeforeReinstall func(context.Context, *sql.Tx) error
	// DisableImpact describes exactly the configurations affected by OnDisable.
	// Only space-local totals may be projected to the operator.
	DisableImpact func(context.Context, *sql.Tx, string) (DisableImpact, error)
	// OnDisable drops transient authority when a module stops accepting work.
	OnDisable func(context.Context, *sql.Tx) error
	Start     func(context.Context, *sql.Tx, string, string) error
	Settle    func(context.Context, *sql.Tx, string, string) error
}

// SnapshotFiles binds immutable file references to their owning module, even
// when the HTTP service is not running. Open receives only the derived key
// for KeyPurpose (nil for unkeyed sources) and must not retain the key slice.
type SnapshotFiles struct {
	KeyPurpose string
	Open       func([]byte) (SnapshotSource, error)
}

// SnapshotSource enumerates committed references from a read-only SQLite
// copy. The validator always reads the staged file, never its live original.
type SnapshotSource func(context.Context, *sql.DB, SnapshotCopy) error
type SnapshotCopy func(directory, name string, validate func(*os.File) error) error

// SpaceHooks let the owner of each optional schema inspect and suspend only
// its own rows. Callbacks run in the space transition's writer transaction.
type SpaceHooks struct {
	Inspect func(context.Context, *sql.Tx, string, int64) (api.SpaceWork, error)
	Pause   func(context.Context, *sql.Tx, string, int64) error
	Resume  func(context.Context, *sql.Tx, string, int64) error
}

type DisableImpact struct {
	// Fingerprint binds the full installation, including non-visible rows.
	Fingerprint string
	Counts      []ConfigurationCount
}

type ConfigurationCount struct {
	Code    string
	Count   int
	Require []string
}

type Entry struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Permission string `json:"permission"`
}
