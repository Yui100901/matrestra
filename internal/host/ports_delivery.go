//go:build (delivery || containers) && !complete

package host

import (
	"context"
	"database/sql"

	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type featurePorts struct {
	engine   *graphs.Service
	delivery *delivery.Service
}

func (*featurePorts) unhealthyAddresses(context.Context, *sql.Tx, access.Subject) (func(string) bool, error) {
	return nil, nil
}
