//go:build (iot || rooms || flows || projects) && !delivery && !containers && !complete

package host

import projects "github.com/Yui100901/matrestra/internal/modules/projects/app"

func attachProjectCards(_ *projects.Service, _ *featurePorts) {}
