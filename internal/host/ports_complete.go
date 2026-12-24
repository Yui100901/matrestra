//go:build complete

package host

import (
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
)

type featurePorts struct {
	engine *graphs.Service
	logs   *logs.Service
}
