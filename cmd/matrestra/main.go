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
	if len(args) > 0 && args[0] == "archive-module" {
		return host.ArchiveModule(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "adopt-permission" {
		return host.Adopt(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "reconcile" {
		return host.Reconcile(ctx, args[1:], out)
	}
	if len(args) == 2 && args[0] == "keygen" {
		return config.Keygen(args[1])
	}
	if len(args) == 1 && args[0] == "modules" {
		modules, err := host.Definitions()
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(modules)
	}
	if len(args) >= 3 && args[0] == "backup" {
		c, err := config.Load(args[3:], os.LookupEnv)
		if err != nil {
			return err
		}
		return host.Snapshot(ctx, args[1], args[2], c)
	}
	if len(args) < 1 || args[0] != "serve" && args[0] != "migrate" && args[0] != "setup-code" && args[0] != "install-root" {
		return errors.New("usage: matrestra modules | archive-module ID --data DIR --key-file FILE | keygen FILE | backup create|verify|restore PATH | setup-code|install-root|migrate|serve --data DIR --key-file FILE [--listen IP:PORT] [--web-dir DIR] [--metrics-token-file FILE] [--device-listen IP:PORT --device-cert FILE --device-key FILE] [--config FILE]")
	}
	c, err := config.Load(args[1:], os.LookupEnv)
	if err != nil {
		return err
	}
	if args[0] == "setup-code" {
		return host.SetupCode(ctx, c, out)
	}
	if args[0] == "install-root" {
		return host.InstallRoot(ctx, c, out)
	}
	if args[0] == "migrate" {
		db, err := host.Open(ctx, c)
		if err != nil {
			return err
		}
		return db.Close()
	}
	return host.Serve(ctx, c, out)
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
