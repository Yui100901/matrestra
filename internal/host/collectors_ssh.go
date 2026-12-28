//go:build ops || complete

package host

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/transport"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func attachCollectors(ctx context.Context, s *services.Service, cases *services.Incidents, init startup) error {
	remote, err := sshService(ctx, s.Runtime, init.master)
	if err != nil {
		return err
	}
	remote.MaintenanceTarget = s.MaintenanceTarget
	cases.Host = remote.MaintenanceRevision
	cases.Sources["systemd"] = systemdIncidentSource(s.Runtime)
	commands := &ops.Service{Runtime: s.Runtime}
	cases.Sources["ops"] = services.IncidentSource{Point: "ops.read", Lookup: commands.IncidentActivity, Nearby: commands.IncidentChanges}
	s.ServerMuted = remote.ServiceMuted
	s.Optional["ssh"] = services.Collector{Revision: remote.MonitorRevision, Collect: func(ctx context.Context, a access.Subject, v api.ServiceAddress, guard func(context.Context, *sql.Tx) error) api.ServiceObservation {
		o := api.ServiceObservation{Stage: "ssh", Quality: "bad", Certificate: "none"}
		err := remote.Monitor(ctx, a, v.Target, v.SourceRevision, guard)
		switch {
		case err == nil:
			o.Quality = "good"
		case errors.Is(err, transport.ErrHost):
			o.Cause = "fingerprint"
		case errors.Is(err, transport.ErrAuth):
			o.Cause = "authentication"
		case errors.Is(err, transport.ErrNetwork):
			o.Cause = "unreachable"
		case errors.Is(err, context.DeadlineExceeded):
			o.Cause = "timeout"
		default:
			o.Cause, o.Quality = "inactive", "unavailable"
		}
		return o
	}}
	return nil
}
