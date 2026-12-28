//go:build ops || complete

package host

import (
	"os"

	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/app"
)

func attachSSHMaintenance(s *remote.Service) {
	monitor := &services.Service{Runtime: s.Runtime, Optional: map[string]services.Collector{
		"ssh": {Revision: s.MaintenanceRevision},
	}}
	s.MaintenanceTarget = monitor.MaintenanceTarget
	s.MaintenanceOptions = monitor.MaintenanceOptions
	plans := &ops.Service{Runtime: s.Runtime, BaseRoot: os.Getenv("MATRESTRA_OPS_ROOT"), Resolve: s.Resolve}
	s.OpsRoot = plans.MountRoot
	s.MaintenanceTasks = plans.MaintenanceTasks
}
