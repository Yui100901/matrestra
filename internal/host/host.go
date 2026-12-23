// Package host is the composition root. Business adapters are assembled here.
package host

//go:generate go run ../../tools/assembly

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"

	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func Definitions() ([]module.Definition, error) {
	defs := []module.Definition{}
	for _, bundle := range installed() {
		def, err := module.Parse(bundle.Manifest)
		if err != nil {
			return nil, err
		}
		defs = append(defs, def)
	}
	return module.Resolve(defs)
}

func router(ready func() bool) *chi.Mux {
	r := chi.NewRouter()
	r.Use(httpx.Secure)
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.Fail(w, 404, "not_found") })
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) { httpx.Fail(w, 405, "method_not_allowed") })
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { httpx.JSON(w, 200, api.Health{Status: "ok"}) })
	r.Get("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !ready() {
			httpx.Fail(w, 503, "unavailable")
			return
		}
		httpx.JSON(w, 200, api.Health{Status: "ready"})
	})
	return r
}

func Serve(ctx context.Context, c config.Config) error {
	db, err := Open(ctx, c)
	if err != nil {
		return err
	}
	defer db.Close()
	if frozen, err := db.Frozen(ctx); err != nil || frozen {
		return errors.New("database isolated: reconciliation required")
	}
	bus := work.New(db)
	accounts, err := app.New(bus, installed())
	if err != nil {
		return err
	}
	master, err := c.Key()
	if err != nil {
		return err
	}
	key, err := db.Subkey(ctx, master, app.AuthenticatorKey)
	defer clear(master)
	if err != nil {
		return err
	}
	err = accounts.ConfigureAuthenticator(key)
	clear(key)
	if err != nil {
		return err
	}
	if err := accounts.Prepare(ctx); err != nil {
		return err
	}
	manager, err := lifecycle.New(ctx, bus, installed(), accounts.Authorize)
	if err != nil {
		return err
	}
	if err := manager.Recover(ctx); err != nil {
		return err
	}
	var stopping atomic.Bool
	r := router(func() bool { return !stopping.Load() && db.Read().PingContext(ctx) == nil })
	mountIdentity(ctx, r, accounts, manager)
	if err := mountFeatures(ctx, r, accounts, bus, master); err != nil {
		return err
	}
	clear(master)
	if c.WebDir != "" {
		root, err := mountConsole(r, c.WebDir)
		if err != nil {
			return err
		}
		defer root.Close()
	}
	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return errors.New("HTTP listener unavailable")
	}
	jobs, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	w := worker(bus)
	accounts.RegisterObjectJobs(w)
	registerWorkers(w, accounts)
	w.AfterCycle = manager.Recover
	go func() { defer close(stopped); w.Run(jobs) }()
	err = run(ctx, ln, r, func() { stopping.Store(true) })
	cancel()
	<-stopped
	return err
}

func run(ctx context.Context, ln net.Listener, h http.Handler, drain func()) error {
	s := http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(ln) }()
	select {
	case <-ctx.Done():
	case <-done:
		return errors.New("HTTP serving stopped unexpectedly")
	}
	drain()
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := s.Shutdown(shutdown); err != nil {
		_ = s.Close()
		return errors.New("HTTP shutdown deadline exceeded")
	}
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		return errors.New("HTTP shutdown failed")
	}
	return nil
}
