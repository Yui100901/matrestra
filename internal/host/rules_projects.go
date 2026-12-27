//go:build rooms || flows || delivery || containers || complete

package host

import (
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
)

func attachSettingUsers(s *projects.Service) {
	s.SettingUsers = (&graphs.Service{Runtime: s.Runtime}).SettingUsers
}

func attachRules(s *graphs.Service, init startup) {
	init.ports.engine = s
	project := projectService(s.Runtime)
	s.Automation = project.RequireUse
	s.ResolveSetting = project.ResolveSetting
	s.CheckProject = project.CheckGraphProject
}
