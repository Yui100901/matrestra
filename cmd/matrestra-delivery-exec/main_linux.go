// Command matrestra-delivery-exec is the static, one-operation Linux executor.
// It contains no controller, listener, database, SSH client or updater.
package main

import (
	"os"

	"github.com/Yui100901/matrestra/internal/modules/delivery/executor"
	"github.com/Yui100901/matrestra/internal/platform/target"
)

func main() {
	if os.Geteuid() == 0 {
		os.Exit(2)
	}
	target.Main(map[string]target.Handler{"build": executor.Build, "deploy": executor.Deploy})
}
