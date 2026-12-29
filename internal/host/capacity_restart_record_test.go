//go:build complete

package host

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/protocol/device"
)

// Only the digest of the complete seat identity crosses the evidence boundary.
// It can be compared across the SDK, the stored lease and the recovered SDK.
func (c *sampleClient) seatReference() string {
	return sampleReference(fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s", c.key.ID, c.binding.BindingID,
		c.binding.BindingGeneration, c.ref.InstallationID, c.Identity().ID))
}

type restartHolder struct {
	Reference    string
	Beat         sampleBeat
	Authorized   bool
	AuthorizedNS int64
}

type restartConnection struct {
	Client         int
	SentNS, DoneNS int64
}

type storedSeat struct {
	Reference                         string
	StartedMS, RefreshedMS, ExpiresMS int64
}

type restartReceipt struct {
	Request             string
	Revision, LicenseMS int64
	Repeated            bool
	Conflict            int
}

type restartBaseline struct {
	Format, Build, Go, OS, Arch, Broker, TLS string
	Protocols                                [3]string
	StartMS, DoneNS, LicenseMS, Revision     int64
	Bindings, Seats                          int
	Holders                                  []restartHolder
	Denied                                   [2]device.Code
	Renewal                                  restartReceipt
}

type restartWindow struct {
	Window                                                                  string
	StartMS, StoppedNS, SubscribedNS, CheckedNS, QuotaNS, RestoredNS, EndMS int64
	ExitCode                                                                int
	Reconnected                                                             []restartConnection
	Stored                                                                  []storedSeat
	Renewal                                                                 restartReceipt
	Denied                                                                  [2]device.Code
	Holders                                                                 []restartHolder
	Bindings, Seats                                                         int
}

type restartEnd struct {
	Complete         bool
	EndMS, ElapsedNS int64
	Ledger           sampleLedger
	SHA256           string
}

// Opt in with a fresh absolute file. Flush each finished stage. An interrupted
// test never gets a completion marker or overwrites evidence from a prior run.
type restartRecorder struct {
	file   *os.File
	digest hash.Hash
}

func newRestartRecorder(t *testing.T) *restartRecorder {
	t.Helper()
	path := os.Getenv("MATRESTRA_CAPACITY_RESTART_FILE")
	if path == "" {
		return nil
	}
	if !filepath.IsAbs(path) {
		t.Fatal("new absolute restart evidence file required")
	}
	return &restartRecorder{newSampleFile(t, filepath.Dir(path), filepath.Base(path)), sha256.New()}
}

func (r *restartRecorder) record(t *testing.T, stage any) {
	t.Helper()
	if r == nil {
		return
	}
	if json.NewEncoder(io.MultiWriter(r.file, r.digest)).Encode(stage) != nil || r.file.Sync() != nil {
		t.Fatal("restart stage evidence incomplete")
	}
}

func (r *restartRecorder) finish(t *testing.T, start time.Time, ledger sampleLedger) {
	t.Helper()
	if r == nil {
		return
	}
	now := time.Now()
	end := restartEnd{true, now.UnixMilli(), now.Sub(start).Nanoseconds(), ledger, hex.EncodeToString(r.digest.Sum(nil))}
	if json.NewEncoder(r.file).Encode(end) != nil || r.file.Sync() != nil || r.file.Close() != nil {
		t.Fatal("restart final marker incomplete")
	}
}
