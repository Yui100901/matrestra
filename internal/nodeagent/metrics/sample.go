// Package metrics takes a bounded, read-only snapshot of local host counters.
// It never enumerates processes or forwards paths or raw system errors.
package metrics

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"runtime"
	"time"
)

type Value struct {
	Percent float64
	Status  string
}

type Sample struct {
	At                int64
	CPU, Memory, Disk Value
}

type counters struct{ total, idle uint64 }

func missing(err error) Value {
	if errors.Is(err, fs.ErrPermission) {
		return Value{Status: "permission"}
	}
	return Value{Status: "unavailable"}
}

func used(total, free uint64) Value {
	if total == 0 {
		return Value{Status: "empty"}
	}
	if free > total {
		return Value{Status: "reset"}
	}
	return Value{Status: "ok", Percent: math.Round(10000*float64(total-free)/float64(total)) / 100}
}

func utilization(a, b counters) Value {
	if b.total <= a.total || b.idle < a.idle {
		return Value{Status: "reset"}
	}
	return used(b.total-a.total, b.idle-a.idle)
}

// Read samples CPU over a short interval, memory and the system volume
// once. A missing metric never substitutes a zero for an actual value.
func Read(ctx context.Context) (Sample, error) {
	first, err := cpu()
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return Sample{}, ctx.Err()
	case <-timer.C:
	}
	load := missing(err)
	if err == nil {
		last, e := cpu()
		if e != nil {
			load = missing(e)
		} else {
			load = utilization(first, last)
		}
	}
	s := Sample{CPU: load, Memory: memory(), Disk: disk(), At: time.Now().UnixMilli()}
	return s, ctx.Err()
}

type Field struct {
	Key   string
	Value any
}

func (s Sample) Fields() []Field {
	fields := []Field{{"system", runtime.GOOS}, {"architecture", runtime.GOARCH}}
	for i, v := range []Value{s.CPU, s.Memory, s.Disk} {
		key := [3]string{"cpu", "memory", "disk"}[i]
		if v.Status == "ok" {
			fields = append(fields, Field{key, v.Percent})
		}
		fields = append(fields, Field{key + "_status", v.Status})
	}
	return fields
}

// SystemDisk reads only the usage of the system volume.
func SystemDisk() Value { return disk() }
