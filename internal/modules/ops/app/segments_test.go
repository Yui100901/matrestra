package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ops/domain"
)

func TestGroupSegmentsCoverEachEligibleHostOnce(t *testing.T) {
	for _, n := range []int{33, 64, 65, 500} {
		request := api.OpsGroupRequest{SnapshotID: "frozen", Kind: "command"}
		out := api.OpsExpansion{TooMany: true, Revision: 3}
		hosts := map[string]string{}
		for i := 0; i < n; i++ {
			id := fmt.Sprintf("host-%03d", i)
			out.Targets = append(out.Targets, api.OpsCandidate{Node: id, NodeRevision: 1})
			hosts["pin-"+id] = id
		}
		parts, err := groupSegments("group", request, out, hosts)
		if err != nil || len(parts) != (n+31)/32 {
			t.Fatal(n, parts, err)
		}
		out.Segments = parts
		index := 0
		for _, p := range parts {
			d := api.OpsDefinition{Name: "segment", SnapshotID: request.SnapshotID, Segment: &p, Kind: "command", Command: "uptime", Threshold: 1}
			for remaining := p.Size; remaining > 0; remaining -= 8 {
				d.Batches = append(d.Batches, min(remaining, 8))
			}
			for range p.Size {
				d.Nodes = append(d.Nodes, out.Targets[index].Node)
				index++
			}
			slices.Reverse(d.Nodes)
			if !matchesSegment(out, d) || !domain.Valid(d, []string{"uptime"}, false, time.Unix(1, 0)) {
				t.Fatal(n, p.Index, "expected full segment")
			}
			d.Segment.RoundID = "other-run"
			if matchesSegment(out, d) {
				t.Fatal("accepted a changed round")
			}
		}
		if index != n {
			t.Fatal("incomplete coverage", n, index)
		}
		delete(hosts, "pin-host-000")
		hosts["different-pin"] = "host-000"
		changed, err := groupSegments("group", request, out, hosts)
		if err != nil || parts[len(parts)-1].Stamp == changed[len(changed)-1].Stamp {
			t.Fatal("identity drift in other segment")
		}
	}
}

func TestGroupContinuationPreservesOperation(t *testing.T) {
	makeSnapshot := func(id string) snapshot {
		d := api.OpsDefinition{Kind: "command", Command: "report", Preset: "recent", Nodes: []string{id}}
		return snapshot{Change: api.OpsChange{Definition: d}, Config: "same", Policies: map[string]InvocationPolicy{id: {Args: []string{"report", "-n", "3"}}}}
	}
	prior, next := makeSnapshot("one"), makeSnapshot("two")
	if !sameGroupOperation(prior, next) {
		t.Fatal("different authorized hosts")
	}
	for _, change := range []func(*snapshot){
		func(n *snapshot) { n.Policies["two"].Args[2] = "4" },
		func(n *snapshot) { n.Change.Definition.Preset = "all" },
		func(n *snapshot) { n.Config = "replacement" },
		func(n *snapshot) { n.Change.Definition.Path = "new-file" },
		func(n *snapshot) { n.Change.Definition.Content = "other" },
		func(n *snapshot) { n.Change.Definition.Validation = "ini" },
		func(n *snapshot) { n.Change.Definition.Baseline = "changed" },
	} {
		next = makeSnapshot("two")
		change(&next)
		if sameGroupOperation(prior, next) {
			t.Fatal("allowed operation drift")
		}
	}
}
