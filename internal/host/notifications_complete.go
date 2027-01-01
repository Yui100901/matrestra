//go:build complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	mail "github.com/Yui100901/matrestra/internal/modules/notifications/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	monitor "github.com/Yui100901/matrestra/internal/modules/services/contract"
	ssh "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (p *featurePorts) shareEvents(s *events.Service)     { p.events = s }
func (p *featurePorts) shareServices(s *services.Service) { p.services = s }
func (p *featurePorts) shareServers(s *ssh.Service)       { p.servers = s }

func (p *featurePorts) attachNotifications(s *mail.Service) {
	if p.servers != nil {
		s.Servers = p.servers.NotificationFeed
		s.Mount = p.servers.MountStamp
		p.servers.NotifyMount = s.MountAlert
	} else if vault, ok := s.Vault.(ssh.Vault); ok {
		server := &ssh.Service{Runtime: s.Runtime, Resolve: nodes.Resolve, Vault: vault}
		s.Servers = server.NotificationFeed
	}
	if p.ops != nil {
		s.Operations = p.ops.NotificationFeed
	}
	if p.delivery != nil {
		s.ExternalJobs = p.delivery.ExternalInbox
	}
	if p.engine != nil {
		projects := projectService(s.Runtime)
		s.Workflows = func(ctx context.Context, tx *sql.Tx, a access.Subject, pref api.NotificationSubscription, choices bool, limit int, emit func(api.NotificationItem)) ([]api.NotificationWorkflowRule, []api.NotificationWorkflowOption, error) {
			// Polling an unsubscribed inbox only needs the permission checks.
			if !choices && len(pref.Workflows) == 0 {
				if _, err := s.ScopeFilter(ctx, tx, "engine.read"); err != nil {
					return nil, nil, err
				}
				_, err := s.ScopeFilter(ctx, tx, "projects.read")
				return nil, nil, err
			}
			names, err := projects.ProjectNames(ctx, tx, a)
			if err != nil {
				return nil, nil, err
			}
			return p.engine.WorkflowInbox(ctx, tx, a, names, pref, choices, limit, emit)
		}
	}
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
			return s.DeviceAlert(ctx, tx, a, n.ID, e.ID, e.Kind)
		}
	}
	if p.services != nil {
		s.Incidents = p.services.IncidentInbox
		s.Monitoring = func(ctx context.Context, tx *sql.Tx, a access.Subject, id, _ string) (string, error) {
			if err := s.Bus.Require(ctx, tx, "services"); err != nil {
				return "", err
			}
			return s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "services.read", Target: monitor.Scope(id)})
		}
		p.services.Notify = s.ServiceAlert
	}
}
