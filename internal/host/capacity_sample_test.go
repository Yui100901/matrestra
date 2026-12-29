//go:build complete

package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/https"
	"github.com/Yui100901/matrestra/internal/modules/mqtt"
	"github.com/Yui100901/matrestra/internal/modules/wss"
	"github.com/Yui100901/matrestra/protocol/device"
)

const (
	sampleInitialSeconds = 7 * 86400
	sampleRenewSeconds   = 60
	sampleWaves          = 3
)

type sampleRegistration struct {
	Client                    int
	Protocol                  string
	SentNS, DoneNS, LicenseMS int64
	OK                        bool
}

type sampleManifest struct {
	Format, Mode, Window, Build, Go, OS, Arch, SQLite, Journal, Broker, TLS                      string
	CPUs, Procs, Sync, Clients, Waves, PeriodSeconds, LeaseSeconds, InitialSeconds, RenewSeconds int
	RegisterMS, StartMS                                                                          int64
	Idle, Registered                                                                             sampleResources
	Enrolled                                                                                     []sampleRegistration
	Ledger                                                                                       sampleLedger
}

type sampleBeat struct {
	Client                                                       int
	SentNS, DoneNS, StartedMS, RefreshedMS, ExpiresMS, LicenseMS int64
	OK                                                           bool
}

type sampleRenewal struct {
	Client                            int
	Request                           string
	SentNS, DoneNS, BeforeMS, AfterMS int64
	Applied, Replays                  int
}

type sampleWave struct {
	Window         string
	Wave           int
	WallMS, DoneNS int64
	Pulses         []sampleBeat
	Renewals       []sampleRenewal
	Ledger         sampleLedger
	Resources      sampleResources
	Unexpected     int
	Mix            *sampleOverlay `json:",omitempty"`
}

type sampleEnd struct {
	Complete                             bool
	EndMS, ElapsedNS                     int64
	Waves, Heartbeats, Renewals, Replays int
	SHA256                               string
}

func sampleBuild(t *testing.T) string {
	t.Helper()
	name, err := os.Executable()
	if err != nil {
		t.Fatal("test executable")
	}
	f, err := os.Open(name)
	if err != nil {
		t.Fatal("test build")
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil {
		t.Fatal("build digest")
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func sampleBroker(t *testing.T) string {
	info, ok := debug.ReadBuildInfo()
	if ok {
		for _, dep := range info.Deps {
			if dep.Path == "github.com/mochi-mqtt/server/v2" {
				return "mochi-mqtt-" + dep.Version
			}
		}
	}
	t.Fatal("missing broker version")
	return ""
}

// No wall-clock override or remote origin. The only accepted input is a
// fresh evidence directory and an optional upper bound on this short run.
func TestCapacitySample(t *testing.T) {
	dir := os.Getenv("MATRESTRA_CAPACITY_DIR")
	if dir == "" {
		t.Skip("opt-in local TLS sample")
	}
	limit := os.Getenv("MATRESTRA_CAPACITY_MAX")
	if limit == "" {
		limit = "40"
	}
	if !filepath.IsAbs(dir) || (limit != "20" && limit != "40" && limit != "100") {
		t.Fatal("use a new absolute directory and a limit of 20, 40 or 100")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal("new evidence directory required")
	}
	build := sampleBuild(t)
	for _, size := range []int{20, 40, 100} {
		label := strconv.Itoa(size)
		ran := false
		ok := t.Run(label, func(t *testing.T) {
			ran = true
			runSample(t, dir, build, size, newSampleLab(t), nil)
		})
		if !ran {
			t.Fatal("cannot skip a lower tier")
		}
		if !ok || limit == label {
			return
		}
	}
}

func newSampleLab(t *testing.T) *licenseLab {
	h := licenseFixture(t, https.Bundle, wss.Bundle, mqtt.Bundle)
	h.bus.Now = time.Now
	return h
}

func newSampleFile(t *testing.T, dir, name string) *os.File {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal("new stage file required")
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func runSample(t *testing.T, dir, build string, size int, h *licenseLab, mix *sampleMixer) {
	t.Helper()
	issue := h.issueChange(size)
	issue.Terms.SeatLimit, issue.Terms.BindingLimit, issue.Terms.DurationSeconds = 1, 1, sampleInitialSeconds
	keys := h.writeLicense(t, issue).Keys
	network := prepareNetwork(t, h, keys)
	m := sampleManifest{Format: "matrestra-capacity-v1", Mode: "short", Window: "normal", Build: build, Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH,
		CPUs: runtime.NumCPU(), Procs: runtime.GOMAXPROCS(0), Broker: sampleBroker(t), TLS: "1.3", Clients: size, Waves: sampleWaves,
		PeriodSeconds: int(device.HeartbeatInterval / time.Second), LeaseSeconds: int(device.SeatLifetime / time.Second),
		InitialSeconds: sampleInitialSeconds, RenewSeconds: sampleRenewSeconds}
	if err := h.db.Read().QueryRowContext(t.Context(), `SELECT sqlite_version(), journal_mode,synchronous FROM pragma_journal_mode,pragma_synchronous`).Scan(&m.SQLite, &m.Journal, &m.Sync); err != nil || m.Journal != "wal" || m.Sync != 2 {
		t.Fatal("SQLite baseline")
	}
	if mix != nil {
		m.Mode, m.Window, m.Waves = "mixed", "mixed", 4
		mix.group(t, network)
	}
	f := newSampleFile(t, dir, fmt.Sprintf("%s-%d.jsonl", m.Window, size))
	hash := sha256.New()
	lines := json.NewEncoder(io.MultiWriter(f, hash))
	record := func(v any) {
		if lines.Encode(v) != nil || f.Sync() != nil {
			t.Fatal("incomplete evidence")
		}
	}
	m.Idle = resourcesAt(t, h)
	m.RegisterMS, m.Enrolled = network.register(t)
	m.Registered = resourcesAt(t, h)
	m.Ledger = network.reconcile(t)
	epoch := time.Now()
	m.StartMS = epoch.UnixMilli()
	record(m)
	if !m.Ledger.matches(size, 0, 0) || slices.ContainsFunc(m.Enrolled, func(e sampleRegistration) bool { return !e.OK }) {
		t.Fatal("enrollment or initial seat count")
	}
	t.Logf("short registration: %d clients, %d bindings, %d seats", size, m.Ledger.Bindings, m.Ledger.Seats)
	previous := make([]sampleBeat, size)
	end := sampleEnd{}
	for wave := range m.Waves {
		w := network.measure(t, epoch, wave, mix)
		record(w)
		var times []int64
		var gap int64
		for i, b := range w.Pulses {
			times = append(times, b.DoneNS-b.SentNS)
			if wave > 0 {
				gap = max(gap, b.DoneNS-previous[i].DoneNS)
				if b.StartedMS != previous[i].StartedMS {
					t.Fatal("seat age changed")
				}
			}
			previous[i] = b
		}
		slices.Sort(times)
		p95, p99 := times[(size*95+99)/100-1], times[(size*99+99)/100-1]
		duration := time.Duration(w.DoneNS) - time.Duration(wave)*device.HeartbeatInterval
		t.Logf("short wave %d: P95 %v P99 %v wave %v gap %v seats %d renewals %d unexpected %d", wave, time.Duration(p95), time.Duration(p99), duration, time.Duration(gap), w.Ledger.Seats, w.Ledger.Renewals, w.Unexpected)
		if w.Unexpected != 0 || w.Resources.FailedWrites != m.Idle.FailedWrites || p95 > int64(time.Second) || p99 > int64(3*time.Second) || duration >= device.HeartbeatInterval ||
			gap >= int64(device.SeatLifetime) || !w.Ledger.matches(size, size, wave*size/20) {
			t.Fatal("stop before next wave or tier")
		}
		end.Waves++
		end.Heartbeats += size
		for _, r := range w.Renewals {
			end.Renewals += r.Applied
			end.Replays += r.Replays
		}
	}
	now := time.Now()
	end.Complete, end.EndMS, end.ElapsedNS, end.SHA256 = true, now.UnixMilli(), now.Sub(epoch).Nanoseconds(), hex.EncodeToString(hash.Sum(nil))
	if json.NewEncoder(f).Encode(end) != nil || f.Sync() != nil || f.Close() != nil {
		t.Fatal("incomplete final marker")
	}
	if mix == nil {
		network.controls(t, dir, end)
	}
}

// Registration starts after one-time credentials, installations and TLS
// transports have been provisioned. No management credential goes on disk.
func (n *sampleNetwork) register(t *testing.T) (int64, []sampleRegistration) {
	rows := make([]sampleRegistration, len(n.clients))
	start := time.Now()
	concurrentSample(len(n.clients), func(i int) {
		c := n.clients[i]
		r := sampleRegistration{Client: i, Protocol: sampleProtocols[i%3], SentNS: time.Since(start).Nanoseconds()}
		if c.enroll(t.Context(), c.ref) == nil && c.Connect(t.Context()) == nil {
			grant, err := c.Activate(t.Context(), c.claim(c.key.Key))
			if err == nil {
				c.binding = grant.Binding(c.ref)
				r.LicenseMS, r.OK = grant.ExpiresAt, true
			}
		}
		r.DoneNS = time.Since(start).Nanoseconds()
		rows[i] = r
	})
	return start.UnixMilli(), rows
}

func concurrentSample(count int, run func(int)) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range count {
		wg.Go(func() { <-start; run(i) })
	}
	close(start)
	wg.Wait()
}

func (n *sampleNetwork) pulse(ctx context.Context, i int, epoch time.Time) sampleBeat {
	c := n.clients[i]
	b := sampleBeat{Client: i, SentNS: time.Since(epoch).Nanoseconds()}
	l, err := c.Heartbeat(ctx, c.binding)
	b.DoneNS = time.Since(epoch).Nanoseconds()
	b.StartedMS, b.RefreshedMS, b.ExpiresMS, b.LicenseMS = l.StartedAt, l.RefreshedAt, l.ExpiresAt, l.LicenseUntil
	b.OK = err == nil && l.Binding == c.binding && l.ExpiresAt-l.RefreshedAt == device.SeatLifetime.Milliseconds()
	if b.OK {
		c.lease = l
	}
	return b
}

func (n *sampleNetwork) measure(t *testing.T, epoch time.Time, index int, mix *sampleMixer) sampleWave {
	h := n.lab
	target := epoch.Add(time.Duration(index) * device.HeartbeatInterval)
	size := len(n.clients)
	w := sampleWave{Window: "normal", Wave: index, Pulses: make([]sampleBeat, size), Renewals: []sampleRenewal{}}
	var commands []api.ApplyLicense
	if index > 0 {
		time.Sleep(time.Until(target.Add(-2 * time.Second)))
		for i := (index - 1) % 20; i < size; i += 20 {
			license := h.license(t, n.clients[i].key.ID)
			change := changeLicense(license, "renew", sampleRenewSeconds)
			commands = append(commands, h.command(t, h.seller, change))
			digest := sha256.Sum256([]byte(change.RequestID))
			w.Renewals = append(w.Renewals, sampleRenewal{Client: i, Request: hex.EncodeToString(digest[:16]), BeforeMS: license.ExpiresAt})
		}
	}
	var jobs []func()
	if mix != nil {
		w.Window = "mixed"
		w.Mix, jobs = mix.prepare(t, n, epoch, index)
	}
	time.Sleep(time.Until(target))
	w.WallMS = time.Now().UnixMilli()
	concurrentSample(size+len(commands)+len(jobs), func(i int) {
		if i < size {
			w.Pulses[i] = n.pulse(t.Context(), i, epoch)
			return
		}
		if i >= size+len(commands) {
			jobs[i-size-len(commands)]()
			return
		}
		r, cmd := &w.Renewals[i-size], commands[i-size]
		r.SentNS = time.Since(epoch).Nanoseconds()
		for range 2 {
			out, err := h.licensing.Apply(h.seller, cmd)
			if err != nil || out.Revision != cmd.Change.Revision+1 {
				break
			}
			if out.Repeated {
				r.Replays++
			} else {
				r.Applied++
			}
		}
		r.DoneNS = time.Since(epoch).Nanoseconds()
	})
	w.DoneNS = time.Since(epoch).Nanoseconds()
	if mix != nil && !mix.settled(t, w.Mix) {
		w.Unexpected++
	}
	for _, b := range w.Pulses {
		if !b.OK {
			w.Unexpected++
		}
	}
	for i := range w.Renewals {
		r := &w.Renewals[i]
		r.AfterMS = h.license(t, n.clients[r.Client].key.ID).ExpiresAt
		if r.Applied != 1 || r.Replays != 1 || r.AfterMS-r.BeforeMS != sampleRenewSeconds*1000 {
			w.Unexpected++
		}
	}
	w.Ledger = n.reconcile(t)
	w.Resources = resourcesAt(t, h)
	return w
}
