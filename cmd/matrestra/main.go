package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Yui100901/matrestra/internal/host"
	"github.com/Yui100901/matrestra/internal/platform/config"
)

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 1 && args[0] == "modules" {
		modules, err := host.Definitions()
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(modules)
	}
	if len(args) < 1 || args[0] != "serve" {
		return errors.New("usage: matrestra modules | serve --data DIR [--listen IP:PORT] [--config FILE]")
	}
	c, err := config.Load(args[1:], os.LookupEnv)
	if err != nil {
		return err
	}
	return host.Serve(ctx, c)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "matrestra:", err)
		os.Exit(1)
	}
}
