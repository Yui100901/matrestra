// Command matrestra-node runs a foreground outbound HTTPS server agent.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/Yui100901/matrestra/internal/nodeagent"
)

var version = "1.0.0"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Printf("matrestra-node %s %s/%s device-v1 state-v1\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}
	if len(os.Args) >= 2 && os.Args[1] == "service" {
		if runService(os.Args[2:]) != nil {
			fmt.Fprintln(os.Stderr, "请通过 Windows 服务控制管理器启动")
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := nodeagent.Command(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
