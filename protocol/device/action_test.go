package device

import (
	"crypto/rand"
	"encoding/json"
	"strings"
	"testing"
)

func TestActionWireShape(t *testing.T) {
	ref := ActionRef{OperationID: rand.Text(), Target: rand.Text(), Attempt: rand.Text(), Generation: 3}
	result := ActionResult{ActionRef: ref, Execution: Execution{Outcome: "succeeded", Outputs: json.RawMessage("{}")}}
	for _, q := range []ActionRequest{{Mode: "pull"}, {Mode: "received", Received: &ref}, {Mode: "query", OperationID: ref.OperationID}, {Mode: "result", Result: &result}} {
		raw, err := json.Marshal(q)
		var copy ActionRequest
		if err != nil || Decode(raw, &copy) != nil || !copy.Valid() {
			t.Fatal(q, err)
		}
	}
	for _, bad := range []string{`{"mode":"pull","target":"other"}`, `{"mode":"pull","url":"https://localhost"}`, `{"mode":"pull","mode":"query"}`, `{"mode":"pull","generation":2}`, `{"mode":"query","operationId":"bad"}`} {
		var q ActionRequest
		if Decode([]byte(bad), &q) == nil && q.Valid() {
			t.Fatal(bad)
		}
	}
	for _, q := range []ActionRequest{{Mode: "query", Received: &ref, OperationID: ref.OperationID}, {Mode: "received", Result: &result}, {Mode: "pull", Received: &ref}, {Mode: "result"}} {
		if q.Valid() {
			t.Fatal(q)
		}
	}
	for _, bad := range []string{"", "null", "[]", `{"out":1,"out":2}`, `{"out":"` + strings.Repeat("<", MaxActionValues/2) + `"}`, `{"out":"` + strings.Repeat("x", MaxActionValues) + `"}`} {
		if ActionValues([]byte(bad)) {
			t.Fatal("invalid action values")
		}
	}
	if (Execution{Outcome: "received"}).Valid() || (Execution{Outcome: "succeeded"}).Valid() || (Execution{Outcome: "failed", Outputs: []byte("{}")}).Valid() {
		t.Fatal("ambiguous outcome")
	}
	if (ActionState{OperationID: ref.OperationID, State: "received", Confirmation: "confirmed"}).Valid(ref.OperationID) {
		t.Fatal("premature confirmation")
	}
}
