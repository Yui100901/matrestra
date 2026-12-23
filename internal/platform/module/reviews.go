package module

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
)

// A provider owns its review records and the reversible effect. The host
// can authorize actions and enforce independence without reading those tables.
type Reviews struct {
	RequiresLicense           bool
	Request, Approve, Execute string
	Create                    func(context.Context, *sql.Tx, Decision) error
	Load                      func(ctx context.Context, tx *sql.Tx, space, id string) (Decision, error)
	Advance                   func(context.Context, *sql.Tx, Decision) error
}

type Decision struct {
	api.Review
	Space     string
	Requester string
	Approver  string
	Scope     api.Scope
}
