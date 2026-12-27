package host

import (
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/internal/platform/access"
)

const nodeCreationKey = "3df1a102-7c5c-4515-8df1-e85cd7aee671"

func oneInventoryWrite[T any](t *testing.T, write func() (T, error)) T {
	t.Helper()
	type result struct {
		out T
		err error
	}
	done := make(chan result, 2)
	for range 2 {
		go func() {
			out, err := write()
			done <- result{out, err}
		}()
	}
	ok, conflict := <-done, <-done
	if ok.err != nil {
		ok, conflict = conflict, ok
	}
	if ok.err != nil || !errors.Is(conflict.err, access.ErrConflict) {
		t.Fatal("concurrent saves", ok.err, conflict.err)
	}
	return ok.out
}
