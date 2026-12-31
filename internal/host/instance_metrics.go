package host

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"runtime/metrics"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/httpx"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type instanceMetrics struct {
	accounts *app.Service
	bus      *work.Bus
	start    time.Time
	scrape   bool
}

func mountInstanceMetrics(r chi.Router, accounts *app.Service, bus *work.Bus, token []byte) {
	m := &instanceMetrics{accounts: accounts, bus: bus, start: time.Now(), scrape: len(token) == 32}
	r.Get(api.Path("instanceMetrics"), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			httpx.Fail(w, 400, "invalid_request")
			return
		}
		data, err := m.read(r.Context())
		httpx.Reply(w, data, err)
	})
	if m.scrape {
		expected := sha256.Sum256(token)
		r.Get("/metrics", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				httpx.Fail(w, 400, "invalid_request")
				return
			}
			if !metricsAuthorized(r.Header.Values("Authorization"), expected) {
				w.Header().Set("WWW-Authenticate", `Bearer realm="metrics"`)
				httpx.Fail(w, 401, "authentication_required")
				return
			}
			w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
			prometheus(w, m.snapshot())
		})
	}
}

func metricsAuthorized(headers []string, expected [32]byte) bool {
	if len(headers) != 1 {
		return false
	}
	typ, value, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(typ, "Bearer") || len(value) != 64 {
		return false
	}
	raw, err := hex.DecodeString(value)
	if err != nil {
		return false
	}
	actual := sha256.Sum256(raw)
	clear(raw)
	return subtle.ConstantTimeCompare(actual[:], expected[:]) == 1
}

func (m *instanceMetrics) read(ctx context.Context) (api.InstanceMetrics, error) {
	err := m.accounts.LocalRead(ctx, "instance.metrics", "platform.modules", func(ctx context.Context, tx *sql.Tx, actor access.Subject) error {
		root, err := m.accounts.IsInstallationRoot(ctx, tx, actor)
		if err != nil {
			return err
		}
		if !root {
			return access.ErrDenied
		}
		return nil
	})
	if err != nil {
		return api.InstanceMetrics{}, err
	}
	return m.snapshot(), nil
}

func poolStats(s sql.DBStats) api.ConnectionPool {
	return api.ConnectionPool{Limit: s.MaxOpenConnections, InUse: s.InUse, Open: s.OpenConnections, Waits: s.WaitCount, WaitSeconds: s.WaitDuration.Seconds()}
}

// Read process counters only. A scrape must remain available when the SQLite
// writer is busy and must never trigger a checkpoint or inspect business rows.
func (m *instanceMetrics) snapshot() api.InstanceMetrics {
	now := time.Now()
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/sched/goroutines:goroutines"}}
	metrics.Read(samples)
	db := m.bus.DB.Stats()
	devices := &m.bus.Devices
	return api.InstanceMetrics{
		At: now.UnixMilli(), UptimeSeconds: int64(now.Sub(m.start) / time.Second),
		HeapBytes: int64(samples[0].Value.Uint64()), Goroutines: int64(samples[1].Value.Uint64()),
		Reads: poolStats(db.Reads), Writes: poolStats(db.Writes), FailedWrites: int64(db.FailedWrites),
		Devices:       api.ExchangeTotals{Active: devices.Active.Load(), Accepted: devices.Accepted.Load(), Rejected: devices.Rejected.Load(), Unavailable: devices.Unavailable.Load(), Failed: devices.Failed.Load()},
		ScrapeEnabled: m.scrape,
	}
}

// All metric names, types and label values are fixed here. Never interpolate
// route paths, error strings, client IDs or installation data.
func prometheus(w io.Writer, v api.InstanceMetrics) {
	number := func(name, kind string, value int64) {
		fmt.Fprintf(w, "# TYPE matrestra_%s %s\nmatrestra_%s %d\n", name, kind, name, value)
	}
	pool := func(name, kind string, read, write any) {
		fmt.Fprintf(w, "# TYPE matrestra_db_%s %s\nmatrestra_db_%s{pool=\"read\"} %v\nmatrestra_db_%s{pool=\"write\"} %v\n", name, kind, name, read, name, write)
	}
	number("uptime_seconds", "gauge", v.UptimeSeconds)
	number("go_heap_bytes", "gauge", v.HeapBytes)
	number("go_goroutines", "gauge", v.Goroutines)
	pool("limit", "gauge", v.Reads.Limit, v.Writes.Limit)
	pool("open", "gauge", v.Reads.Open, v.Writes.Open)
	pool("in_use", "gauge", v.Reads.InUse, v.Writes.InUse)
	pool("wait_total", "counter", v.Reads.Waits, v.Writes.Waits)
	pool("wait_seconds_total", "counter", v.Reads.WaitSeconds, v.Writes.WaitSeconds)
	number("db_failed_writes_total", "counter", v.FailedWrites)
	number("device_active", "gauge", v.Devices.Active)
	fmt.Fprintln(w, "# TYPE matrestra_device_exchanges_total counter")
	for _, result := range []struct {
		name  string
		count int64
	}{
		{"accepted", v.Devices.Accepted}, {"rejected", v.Devices.Rejected}, {"unavailable", v.Devices.Unavailable}, {"failed", v.Devices.Failed},
	} {
		fmt.Fprintf(w, "matrestra_device_exchanges_total{result=%q} %d\n", result.name, result.count)
	}
}
