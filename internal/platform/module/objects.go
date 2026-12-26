package module

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
)

// ObjectProvider is an optional, in-process contract for bounded object sets.
// Implementations resolve trusted facts in the given space. Apply performs
// local SQL only, in the same transaction as the final authorization check.
type ObjectProvider struct {
	// ScopeOnly supplies targets to IAM for scoped grants and capability
	// queries. Business endpoints remain exclusively with their owner.
	// Source reuses only the target enumerator of a required provider.
	// Permissions and business handlers are always resolved for this module.
	Source                string
	ScopeOnly             bool
	Read, Deploy, Operate string
	Reviews               *Reviews
	List                  func(ctx context.Context, tx *sql.Tx, space string) ([]Target, error)
	// AuditOperations returns operation and target IDs, never instructions or
	// values. The caller must intersect them with the viewer's read scope.
	AuditOperations func(context.Context, *sql.Tx, string, string) (map[string]string, error)
	Apply           func(ctx context.Context, tx *sql.Tx, space, id, permission, operation string) error
}

type Target struct {
	api.Object
	// Only supply a name if the provider's ordinary Read check on this
	// complete scope suffices to view it. Leave composite/private names empty.
	DisplayName    string
	Space          string
	TriggerAllowed bool
	Licensed       bool
	// Only live catalog projections identify their originating provider
	// and kind. These are internal facts, never an authorization or a label.
	ProjectionOwner string
	ProjectionKind  string
}
