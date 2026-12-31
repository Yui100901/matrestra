// Package host is the composition root. Business adapters are assembled here.
package host

//go:generate go run ../../tools/assembly
//go:generate go run ../../tools/executors

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	iamhttp "github.com/Yui100901/matrestra/internal/modules/iam/http"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/config"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/lifecycle"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/store"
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

func Serve(ctx context.Context, c config.Config, out io.Writer) error {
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
	token, err := c.MetricsToken(master)
	if err != nil {
		return err
	}
	defer clear(token)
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
	if err := provisionRoot(ctx, accounts, c.Data, false, out); err != nil {
		return err
	}
	if err := accounts.Prepare(ctx); err != nil {
		return err
	}
	manager, err := lifecycle.New(ctx, bus, installed(), accounts.Authorize)
	if err != nil {
		return err
	}
	manager.CanSummarize = accounts.CanSummarize
	if err := manager.Recover(ctx); err != nil {
		return err
	}
	var stopping atomic.Bool
	r := router(func() bool { return !stopping.Load() && db.Read().PingContext(ctx) == nil })
	checks := moduleChecks{}
	mountIdentity(ctx, r, accounts, manager, checks)
	w := worker(bus)
	accounts.RegisterObjectJobs(w)
	schemas, err := Schemas()
	if err != nil {
		return err
	}
	sources, err := db.SnapshotSources(ctx, master, schemas)
	if err != nil {
		return err
	}
	backups := &store.InstanceBackups{DB: db, Schemas: schemas, WebDir: c.WebDir, Sources: sources}
	if err := mountFeatures(ctx, r, accounts, startup{master: master, worker: w, checks: checks, spaceChecks: manager.SpaceChecks}); err != nil {
		return err
	}
	mountInstanceMetrics(r.With(iamhttp.Protect(accounts)), accounts, bus, token)
	clear(token)
	(&instanceBackups{accounts: accounts, bus: bus, data: backups, key: c.Key}).mount(r.With(iamhttp.Protect(accounts)))
	if c.WebDir != "" {
		root, err := mountConsole(r, c.WebDir)
		if err != nil {
			return err
		}
		defer root.Close()
	}
	// Reserve the management address first. A saved device port conflict
	// must leave the console available to repair the device listener.
	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return errors.New("HTTP listener unavailable")
	}
	defer ln.Close()
	checks.devices(false, false)
	if deviceGateway != nil {
		_, handler, err := deviceGateway(ctx, c, access.Runtime{Bus: bus, Authority: accounts}, master, brokerOptions{routes: r.With(iamhttp.Protect(accounts)), checks: checks})
		if err != nil {
			return err
		}
		defer handler.(io.Closer).Close()
	} else if c.DeviceListen != "" || c.DeviceCert != "" || c.DeviceKey != "" {
		return errors.New("device TLS listener not installed or not configured")
	}
	var serveBroker func(context.Context)
	if brokerGateway != nil {
		serveBroker, err = brokerGateway(ctx, c, access.Runtime{Bus: bus, Authority: accounts}, master, brokerOptions{routes: r.With(iamhttp.Protect(accounts)), checks: checks})
		if err != nil {
			return err
		}
	} else if c.MQTTURL != "" {
		return errors.New("broker adapter not installed")
	}
	clear(master)
	jobs, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	w.AfterCycle = manager.Recover
	go func() { defer close(stopped); w.Run(jobs) }()
	brokerStopped := make(chan struct{})
	if serveBroker != nil {
		go func() { defer close(brokerStopped); serveBroker(jobs) }()
	} else {
		close(brokerStopped)
	}
	err = run(ctx, ln, r, func() { stopping.Store(true) })
	cancel()
	<-stopped
	<-brokerStopped
	return err
}

func run(ctx context.Context, ln net.Listener, h http.Handler, drain func()) error {
	return serveListener(ctx, ln, h, drain, false)
}

type brokerOptions struct {
	routes chi.Router
	checks moduleChecks
}

type featureBroker func(context.Context, config.Config, access.Runtime, []byte, ...brokerOptions) (func(context.Context), error)

type featureGateway func(context.Context, config.Config, access.Runtime, []byte, ...brokerOptions) (net.Listener, http.Handler, error)

// Both listeners are bound before either accepts connections. A failure on
// either side drains its peer before the database or workers are stopped.
func runListeners(ctx context.Context, management net.Listener, console http.Handler, port net.Listener, channel http.Handler, drain func()) error {
	if port == nil {
		return run(ctx, management, console, drain)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 2)
	go func() { result <- run(ctx, management, console, drain) }()
	go func() { result <- serveListener(ctx, port, channel, func() {}, true) }()
	first := <-result
	cancel()
	return errors.Join(first, <-result)
}

func serveListener(ctx context.Context, ln net.Listener, h http.Handler, drain func(), device bool) error {
	s := http.Server{
		Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	if device {
		s.ReadTimeout = 10 * time.Second
		s.WriteTimeout = 10 * time.Second
		s.IdleTimeout = 15 * time.Second
		s.MaxHeaderBytes = 8 << 10
		// Standard TLS diagnostics can contain peer-supplied data.
		s.ErrorLog = log.New(io.Discard, "", 0)
		if closer, ok := h.(io.Closer); ok {
			defer closer.Close()
		}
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
