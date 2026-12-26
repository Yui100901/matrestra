//go:build delivery || containers || complete

package host

import (
	"crypto/rand"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
)

// The disposable P4 fixture exercises the actual SSH operation and its durable
// receipt. The first three attempts fail before writing the sole artifact.
func TestOptInP4RetryExit75(t *testing.T) {
	b := newBuildLab(t, []string{"build"})
	p := b.profile(t, api.BuildProfile{Name: "临时失败", Script: `if [ "$MATRESTRA_ITERATION" -lt 4 ]; then exit 75; fi
printf ok > result.txt`, Products: []api.BuildProduct{{Name: "result", Kind: "file", Path: "result.txt"}}})
	node := buildNode(p, "check")
	node.RetryExit75 = true
	if v := b.run(t, graphSequence(node)); v.Run.Status != "cancelled" {
		t.Fatal("unreviewed profile", v)
	}
	p.RetrySafe = true
	p = b.profile(t, p)
	if v := b.run(t, graphSequence(buildNode(p, "once"))); v.Run.Status != "failed" || len(v.Attempts) != 1 {
		t.Fatal("implicit retry", v)
	}
	node = buildNode(p, "check")
	node.RetryExit75 = true
	ref := publishGraph(t, b.graph, b.actor, graphSequence(node))
	run, err := b.graph.Start(b.actor, api.StartGraph{GraphRef: ref, Entry: "entry", Key: rand.Text()})
	if err != nil {
		t.Fatal(err)
	}
	for i, delay := range []time.Duration{0, time.Second, 2 * time.Second, 4 * time.Second} {
		b.now = b.now.Add(delay)
		b.worker.Cycle(t.Context())
		v, err := b.graph.Progress(b.actor, api.RunRef{ID: run.ID})
		if err != nil || len(v.Attempts) != min(4, i+2) || v.Attempts[i].Iteration != i+1 {
			t.Fatal(v, err)
		}
		r, err := b.svc.Builds(b.actor, api.ProjectRef{ID: p.ProjectID})
		if err != nil || len(r.Recent) != i+2 {
			t.Fatal(r, err)
		}
		// The control and first attempt share a clock tick, so their
		// random IDs decide the order in the project history.
		attempt := v.Attempts[i]
		index := slices.IndexFunc(r.Recent, func(build api.BuildResult) bool { return build.ID == attempt.Operation })
		if index < 0 {
			t.Fatalf("no build receipt for operation %s", attempt.Operation)
		}
		build := r.Recent[index]
		if build.RunID != run.ID || build.Step != node.ID || build.Iteration != i+1 || build.Status != attempt.Status {
			t.Fatal(build, attempt)
		}
		if i == 3 {
			if build.Exit != 0 || len(build.Artifacts) != 1 || v.Run.Status != "success" || v.Steps[2].Status != "success" {
				t.Fatal(build, v)
			}
		} else if build.Exit != 75 || len(build.Artifacts) != 0 || v.Run.Status != "running" || v.Steps[1].Status != "waiting" || v.Steps[2].Iteration != 0 {
			t.Fatal(build, v)
		}
		t.Logf("run=%s attempt=%d delay=%s exit=%d artifacts=%d state=%s", run.ID, i+1, delay, build.Exit, len(build.Artifacts), v.Run.Status)
	}
	p.Script = "exit 74"
	p = b.profile(t, p)
	node = buildNode(p, "permanent")
	node.RetryExit75 = true
	if v := b.run(t, graphSequence(node)); v.Run.Status != "failed" || len(v.Attempts) != 1 {
		t.Fatal("unexpected exit was retried", v)
	}
}
