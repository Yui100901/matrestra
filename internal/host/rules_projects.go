//go:build delivery || complete

package host

import graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"

type featurePorts struct{ engine *graphs.Service }

func attachRules(s *graphs.Service, init startup) {
	init.ports.engine = s
	s.Automation = projectService(s.Runtime).RequireUse
}
