package executor

import (
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/ops/domain/constraints"
)

func TestPriorBoundToRunAndDigests(t *testing.T) {
	contents := []byte("before\nmultiple\nlines")
	before, after := digest(contents), digest([]byte("after"))
	prior := encodePrior("run", before, after, contents)
	if got, ok := previous(prior, "run", before, after); !ok || string(got) != string(contents) {
		t.Fatal("did not recover original")
	}
	if constraints.Relative(backupName("cfg")) {
		t.Fatal("backup visible from file API")
	}
	for _, tc := range []struct {
		body               []byte
		run, before, after string
	}{
		{prior, "other", before, after}, {prior, "run", after, before}, {prior, "run", before, before},
		{prior[:len(prior)-1], "run", before, after}, {prior, "run", "missing", after},
		{encodePrior("run", "missing", after, contents), "run", "missing", after},
	} {
		if _, ok := previous(tc.body, tc.run, tc.before, tc.after); ok {
			t.Fatal("accepted unrelated or corrupted backup")
		}
	}
	if _, ok := previous(encodePrior("run", "missing", after, nil), "run", "missing", after); !ok {
		t.Fatal("missing marker")
	}
}
