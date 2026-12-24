//go:build (delivery || containers) && !complete

package host

import (
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
)

type featurePorts struct {
	engine   *graphs.Service
	delivery *delivery.Service
}
