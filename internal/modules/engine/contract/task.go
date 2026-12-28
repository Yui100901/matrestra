package contract

import (
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

// OutputUse is derived only from the downstream bindings in a graph plan.
type OutputUse struct {
	Node, Input, Port string
	Optional          bool
}

// Task is an in-process snapshot. Parameters are the resolved entry values,
// including explicit empty values and defaults. Credentials stay references.
// Job.ID identifies an effect, Job.Generation only identifies its current lease.
type Task struct {
	BuildArgs          []api.BuildArgument
	RetryOf            *api.DeployRetryRef
	Job                work.Job
	Actor              access.Subject
	Run                api.GraphRun
	Step               string
	Iteration          int
	RetryExit75        bool
	Uses               []OutputUse
	Ports              []api.GraphPort
	Environment        []api.GraphEnvironmentSource
	Parameters, Inputs []api.GraphValue
}
