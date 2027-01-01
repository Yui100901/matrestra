//go:build complete

package host

import (
	"context"
	"database/sql"

	assistant "github.com/Yui100901/matrestra/internal/modules/ai/app"
	containers "github.com/Yui100901/matrestra/internal/modules/containers/app"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	ssh "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type featurePorts struct {
	containers *containers.Service
	events     *events.Service
	services   *services.Service
	servers    *ssh.Service
	delivery   *delivery.Service
	scenes     *scenes.Service
	engine     *graphs.Service
	logs       *logs.Service
	ops        *ops.Service
}

func (p *featurePorts) shareOps(s *ops.Service) { p.ops = s }
func (p *featurePorts) attachControls(s *assistant.Service) {
	if p.ops != nil {
		s.Commands = p.ops
	}
}

func (p *featurePorts) unhealthyAddresses(ctx context.Context, tx *sql.Tx, a access.Subject) (func(string) bool, error) {
	if p.services == nil {
		return nil, nil
	}
	return p.services.UnhealthyAddresses(ctx, tx, a)
}
