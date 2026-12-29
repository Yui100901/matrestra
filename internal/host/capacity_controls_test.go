//go:build complete

package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

// Faults and expected rejections are deliberately outside normal.jsonl.
// This is an in-process gateway/database reopen, not an OS crash drill.
type sampleRecovery struct {
	Window               string
	StartMS, RestoredNS  int64
	Affected, Unexpected int
	Persistent, After    sampleLedger
	Pulses               []sampleBeat
}
type sampleChecks struct {
	NormalSHA256    string
	Clients, Denied int
	Recovery        []sampleRecovery
	Competition     []string
	HotLedger       sampleLedger
	Complete        bool
}

func (n *sampleNetwork) controls(t *testing.T, dir string, end sampleEnd) {
	size := len(n.clients)
	f := newSampleFile(t, dir, fmt.Sprintf("controls-%d.json", size))
	checks := sampleChecks{NormalSHA256: end.SHA256, Clients: size}
	defer func() {
		if json.NewEncoder(f).Encode(checks) != nil || f.Sync() != nil || f.Close() != nil {
			t.Error("control evidence")
		}
	}()
	for i := range 3 {
		c := n.clients[i]
		other := n.clients[(i+1)%3]
		err := c.Authorize(t.Context(), other.binding, device.Feature{Key: "edit", Capability: 2})
		if !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
			t.Fatal("foreign binding was not denied")
		}
		checks.Denied++
	}
	for _, window := range []string{"broker", "gateway-reopen"} {
		r := n.recoverSample(t, window)
		checks.Recovery = append(checks.Recovery, r)
		t.Logf("%s: %d affected, %d persistent seats, %d after full pulse, recovery %v", window, r.Affected, r.Persistent.Seats, r.After.Seats, time.Duration(r.RestoredNS))
		if r.Unexpected != 0 || r.RestoredNS > int64(time.Minute) || !r.Persistent.matches(size, size, end.Renewals) || !r.After.matches(size, size, end.Renewals) {
			t.Fatal("incomplete recovery or lost seats")
		}
	}
	n.closeClients()
	n.stopNative()
	n.stopBridge()
	n.broker.stop()
	// A separate fixture lets the three transports compete for one key
	// without silently using any of the preceding registry or seat counts.
	h := newSampleLab(t)
	issue := h.issueChange(1)
	issue.Terms.DurationSeconds = sampleInitialSeconds
	key := h.writeLicense(t, issue).Keys[0]
	hot := prepareNetwork(t, h, []api.IssuedKey{key, key, key})
	_, rows := hot.register(t)
	for _, row := range rows {
		if !row.OK {
			t.Fatal("competition enrollment")
		}
	}
	checks.Competition = make([]string, len(rows))
	concurrentSample(len(rows), func(i int) {
		c := hot.clients[i]
		lease, err := c.Heartbeat(t.Context(), c.binding)
		if err == nil {
			c.lease = lease
			checks.Competition[i] = "accepted"
		} else if errors.Is(err, terminal.Rejection{Code: device.SeatQuota}) {
			checks.Competition[i] = "quota"
		}
	})
	checks.HotLedger = hot.reconcile(t)
	quota := 0
	for i, outcome := range checks.Competition {
		c := hot.clients[i]
		err := c.Authorize(t.Context(), c.binding, device.Feature{Key: "edit", Capability: 2})
		switch outcome {
		case "quota":
			quota++
			if !errors.Is(err, terminal.Rejection{Code: device.BusinessDenied}) {
				t.Fatal("unseated entitlement")
			}
		case "accepted":
			if err != nil {
				t.Fatal("missing entitlement")
			}
		default:
			t.Fatal("unexpected seat response")
		}
	}
	if quota != 1 || !checks.HotLedger.matches(3, 2, 0) {
		t.Fatal("wrong competition result")
	}
	t.Log("competition: 3 bindings, 2 persistent seats, 1 expected rejection")
	checks.Complete = true
}

func (n *sampleNetwork) recoverSample(t *testing.T, window string) sampleRecovery {
	h := n.lab
	size := len(n.clients)
	start := time.Now()
	r := sampleRecovery{Window: window, StartMS: start.UnixMilli(), Pulses: make([]sampleBeat, size)}
	affected := func(i int) bool { return window != "broker" || i%3 == 2 }
	if window == "broker" {
		n.broker.stop()
		r.Persistent = n.reconcile(t)
		n.startBroker(t)
		n.broker.wait(t)
		for i := range n.clients {
			if affected(i) {
				n.dial(t, i)
			}
		}
	} else {
		n.closeClients()
		n.stopNative()
		n.stopBridge()
		h.now = time.Now()
		h.reopen()
		h.bus.Now = time.Now
		h.s = newAccounts(t, h.lab)
		h.attach()
		h.attachLicense(t)
		r.Persistent = n.reconcile(t)
		n.startHost(t)
	}
	for i := range n.clients {
		if affected(i) {
			r.Affected++
		}
	}
	concurrentSample(size, func(i int) {
		if affected(i) && n.clients[i].Connect(t.Context()) != nil {
			return
		}
		r.Pulses[i] = n.pulse(t.Context(), i, start)
	})
	r.RestoredNS = time.Since(start).Nanoseconds()
	for _, b := range r.Pulses {
		if !b.OK {
			r.Unexpected++
		}
	}
	r.After = n.reconcile(t)
	return r
}
