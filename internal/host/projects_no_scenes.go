//go:build delivery || containers || projects

package host

import projects "github.com/Yui100901/matrestra/internal/modules/projects/app"

func attachProjectScenes(_ *projects.Service) {}
