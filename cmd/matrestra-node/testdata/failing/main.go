// Lifecycle test fixture. Passes the version check and fails on startup.
package main

import (
	"fmt"
	"os"
	"runtime"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Printf("matrestra-node 1.0.2 %s/%s device-v1 state-v1\n", runtime.GOOS, runtime.GOARCH)
		return
	}
	os.Exit(1)
}
