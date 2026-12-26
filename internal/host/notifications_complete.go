//go:build complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (p *featurePorts) shareEvents(s *events.Service)     { p.events = s }
func (p *featurePorts) shareServices(s *services.Service) { p.services = s }

func (p *featurePorts) attachNotifications(s *mail.Service) {
	if p.events != nil {
		s.Device = p.events.DeliveryStamp
		local := p.events.Notify
		p.events.Notify = func(ctx context.Context, tx *sql.Tx, a access.Subject, n api.Node, e api.DeviceEvent) error {
			if err := local(ctx, tx, a, n, e); err != nil {
				return err
			}
			if e.Kind == "event" {
				return nil
			}
			return s.DeviceAlert(ctx, tx, a, n.ID, e.ID)
		}
	}
	if p.services != nil {
		s.Monitoring = func(ctx context.Context, tx *sql.Tx, a access.Subject, id, _ string) (string, error) {
			if err := s.Bus.Require(ctx, tx, "services"); err != nil {
				return "", err
			}
			return s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "services.read", Target: monitor.Scope(id)})
		}
		p.services.Notify = s.ServiceAlert
	}
}
