//go:build delivery || complete

package host

import graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"

func attachRules(s *graphs.Service) {
	s.Automation = projectService(s.Runtime).RequireUse
}
