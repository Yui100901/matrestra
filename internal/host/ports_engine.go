//go:build (rooms || flows || engine || delivery || ai) && !complete

package host

import graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"

type featurePorts struct{ engine *graphs.Service }
