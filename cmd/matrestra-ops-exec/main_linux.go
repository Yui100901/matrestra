// Command matrestra-ops-exec handles one SSH log read or approved operation.
package main

import (
	logs "github.com/Yui100901/matrestra/internal/modules/logs/executor"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/executor"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

func main() {
	target.Main(map[string]target.Handler{"logs": logs.Read, "ops": ops.Invoke, "archive": ops.Archive})
}
