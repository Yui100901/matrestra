//go:build complete

package host

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// Cumulative counters include the in-process clients, Broker and fixture.
// SQLite NOOP reports frames without forcing a checkpoint during the run.
type sampleResources struct {
	AtMS, CPUUS, ResidentBytes, Handles              int64
	HeapBytes                                        uint64
	DatabaseBytes, WALBytes, LogFrames, Checkpointed int64
	WriterWaits, WriterWaitNS, ReaderWaitNS          int64
	FailedWrites                                     uint64
}

func resourcesAt(t *testing.T, h *licenseLab) sampleResources {
	t.Helper()
	db := h.db.Read()
	var path string
	if err := db.QueryRowContext(t.Context(), "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path); err != nil {
		t.Fatal("fixture database location")
	}
	size := func(name string) int64 {
		f, err := os.Stat(name)
		if err != nil {
			t.Fatal("fixture database size")
		}
		return f.Size()
	}
	var r sampleResources
	r.AtMS = time.Now().UnixMilli()
	r.CPUUS, r.ResidentBytes, r.Handles = sampleProcess()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	r.HeapBytes = m.HeapAlloc
	r.DatabaseBytes, r.WALBytes = size(path), size(path+"-wal")
	var busy int
	if err := db.QueryRowContext(t.Context(), "PRAGMA wal_checkpoint(NOOP)").Scan(&busy, &r.LogFrames, &r.Checkpointed); err != nil || busy != 0 {
		r.LogFrames, r.Checkpointed = -1, -1
	}
	stats := h.db.Stats()
	r.WriterWaits, r.WriterWaitNS, r.ReaderWaitNS, r.FailedWrites = stats.Writes.WaitCount, stats.Writes.WaitDuration.Nanoseconds(), stats.Reads.WaitDuration.Nanoseconds(), stats.FailedWrites
	return r
}

type sampleLedger struct {
	Bindings, Seats, Activations, Renewals, AddedSeconds, Operations, WrongSeats int
}

// Observe both commercial history and paid time, not just HTTP or PUBACK.
// Match every active row to the actual SDK receipt before emitting counts.
func (n *sampleNetwork) reconcile(t *testing.T) sampleLedger {
	t.Helper()
	var v sampleLedger
	db := n.lab.db.Read()
	err := db.QueryRowContext(t.Context(), `SELECT
      (SELECT count(*) FROM license_bindings WHERE ended_at=0),
      (SELECT count(*) FROM license_activations),
      (SELECT count(*) FROM license_events WHERE action='licenses.renew'),
      (SELECT coalesce(sum((expires_at-activated_at)/1000-?),0) FROM license_registry WHERE activated_at>0),
      (SELECT count(*) FROM license_operations)`, sampleInitialSeconds).Scan(&v.Bindings, &v.Activations, &v.Renewals, &v.AddedSeconds, &v.Operations)
	if err != nil {
		t.Fatal("commercial ledger")
	}
	holders := make(map[string]*sampleClient, len(n.clients))
	for _, c := range n.clients {
		if c.lease.BindingID != "" {
			holders[c.binding.BindingID] = c
		}
	}
	now := time.Now().UnixMilli()
	rows, err := db.QueryContext(t.Context(), `SELECT l.binding_id,l.license_id,l.installation_id,l.device_id,
      l.binding_generation,l.started_at,l.refreshed_at,l.expires_at FROM license_leases l
      JOIN license_bindings b ON l.binding_id=b.id AND l.space_id=b.space_id AND l.license_id=b.license_id
        AND l.installation_id=b.installation_id AND l.device_id=b.device_id AND b.ended_at=0
      WHERE l.refreshed_at<=? AND l.expires_at>?`, now, now)
	if err != nil {
		t.Fatal("seat ledger")
	}
	defer rows.Close()
	for rows.Next() {
		var id, key, installation, deviceID string
		var gen, started, refreshed, expires int64
		if err := rows.Scan(&id, &key, &installation, &deviceID, &gen, &started, &refreshed, &expires); err != nil {
			t.Fatal("seat scan")
		}
		v.Seats++
		c := holders[id]
		if c == nil || c.key.ID != key || c.ref.InstallationID != installation || c.Identity().ID != deviceID ||
			gen != c.binding.BindingGeneration || started != c.lease.StartedAt || refreshed != c.lease.RefreshedAt || expires != c.lease.ExpiresAt {
			v.WrongSeats++
		}
		delete(holders, id)
	}
	if rows.Err() != nil {
		t.Fatal("incomplete seat scan")
	}
	v.WrongSeats += len(holders)
	return v
}

func (l sampleLedger) matches(clients, seats, renewals int) bool {
	return l.Bindings == clients && l.Activations == clients && l.Seats == seats && l.WrongSeats == 0 &&
		l.Renewals == renewals && l.AddedSeconds == renewals*sampleRenewSeconds && l.Operations == renewals+1
}
