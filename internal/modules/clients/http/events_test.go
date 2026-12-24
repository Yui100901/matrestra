package clientshttp

import (
	"strconv"
	"testing"
)

func TestConcurrentStreamLimits(t *testing.T) {
	s := streams{grants: map[string]int{}}
	for n := range 32 {
		grant := strconv.Itoa(n)
		for range 4 {
			if !s.reserve(grant) {
				t.Fatal("premature stream limit")
			}
		}
		if s.reserve(grant) {
			t.Fatal("more than four streams for one grant")
		}
	}
	if s.reserve("extra") {
		t.Fatal("global stream bound")
	}
	s.release("0")
	if !s.reserve("extra") {
		t.Fatal("slot not released")
	}
	s.release("extra")
	for n := range 32 {
		for i := range 4 {
			if n == 0 && i == 0 {
				continue
			}
			s.release(strconv.Itoa(n))
		}
	}
	if len(s.grants) != 0 || s.active != 0 {
		t.Fatal("leaked stream bookkeeping")
	}
}
