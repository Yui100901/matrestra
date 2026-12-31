package metrics

import (
	"context"
	"errors"
	"io/fs"
	"testing"
)

func TestCounterBoundaries(t *testing.T) {
	if v := utilization(counters{100, 40}, counters{200, 60}); v.Percent != 80 || v.Status != "ok" {
		t.Fatal(v)
	}
	for _, v := range []Value{utilization(counters{9, 2}, counters{8, 3}), utilization(counters{5, 3}, counters{6, 1}), used(5, 6)} {
		if v.Status != "reset" {
			t.Fatal(v)
		}
	}
	if missing(fs.ErrPermission).Status != "permission" || used(0, 0).Status != "empty" {
		t.Fatal("missing status")
	}
	s := Sample{CPU: missing(fs.ErrPermission), Disk: used(0, 0), Memory: used(100, 20)}
	if len(s.Fields()) != 6 {
		t.Fatal("missing counters reported")
	}
	for _, field := range s.Fields() {
		if field.Key == "cpu" || field.Key == "disk" {
			t.Fatal("reported invented zero")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Read(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
