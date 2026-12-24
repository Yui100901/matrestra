//go:build ai || engine

package host

import graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"

func attachRules(*graphs.Service, startup) {}
