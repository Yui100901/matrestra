//go:build delivery || containers || complete

package host

import (
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/app"
)

func attachSSHDelivery(s *remote.Service) {
	d := &delivery.Service{Runtime: s.Runtime, Project: projects.Workspace}
	d.Use = projectService(s.Runtime).RequireUse
	s.MaintenanceDelivery = d.MaintenanceDelivery
}
