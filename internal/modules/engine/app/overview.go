package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// RunOverview exposes counts, never graph inputs, free-form failure reasons,
// user-defined step identifiers, traces, or intermediate provider outputs.
type RunOverview struct {
	Check                                       access.ObjectCheck
	Version                                     int64
	Status                                      string
	Total, Failed, Skipped, Waiting, Successful int
}

func (s *Service) RunOverview(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (RunOverview, error) {
	var o RunOverview
	x, err := load(ctx, tx, a.Space, id)
	if err != nil {
		return o, err
	}
	o.Check = access.ObjectCheck{Point: "engine.read", Target: contract.Scope(x.GraphID)}
	if err = s.Demand(ctx, tx, o.Check.Point, o.Check.Target); err != nil {
		return o, err
	}
	o.Version, o.Status, o.Total = x.Version, x.Status, len(x.State.Steps)
	for _, step := range x.State.Steps {
		switch step.Status {
		case "failed":
			o.Failed++
		case "skipped":
			o.Skipped++
		case "waiting":
			o.Waiting++
		case "success":
			o.Successful++
		}
	}
	return o, nil
}
