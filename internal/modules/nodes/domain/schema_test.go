package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func number(x float64) *float64 { return &x }

func TestTypedValues(t *testing.T) {
	fields := []api.FieldSpec{
		{Key: "sample", Type: "number", Required: true, Minimum: number(-10.5), Maximum: number(50)},
		{Key: "count", Type: "integer", Minimum: number(0)},
		{Key: "state", Type: "string", Choices: []string{"自动", "开"}, MaxLength: 2},
		{Key: "ok", Type: "boolean"},
	}
	for _, v := range []string{`{"sample":-10.5}`, `{"sample":50,"count":0,"state":"自动","ok":true}`} {
		if !Values(fields, []byte(v)) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{`{}`, `null`, `{"sample":1} {}`, `{"sample":1,"sample":2}`, `{"sample":1,"count":1.00000000000000001}`, `{"sample":null}`, `{"sample":-11}`, `{"sample":51}`, `{"sample":1,"count":1.1}`, `{"sample":1,"count":-1}`, `{"sample":1,"count":9007199254740992}`, `{"sample":1,"state":"no"}`, `{"sample":1,"ok":1}`, `{"sample":1,"other":false}`} {
		if Values(fields, []byte(v)) {
			t.Fatal("invalid message accepted", v)
		}
	}
}

func TestVersionRulesAndEndpointValidation(t *testing.T) {
	input := api.FieldSpec{Key: "level", Type: "integer", Minimum: number(0), Maximum: number(10)}
	action := api.ActionSpec{Key: "adjust", Risk: "high", Access: "licensed", Inputs: []api.FieldSpec{input}, Outputs: []api.FieldSpec{}}
	v := api.NodeType{Kind: "device", Name: "温度", Schema: api.NodeSchema{Properties: []api.FieldSpec{}, Events: []api.EventSpec{}, Actions: []api.ActionSpec{action}}}
	if !Definition(v) {
		t.Fatal("valid definition")
	}
	v.Schema.Actions[0].Access = ""
	if Definition(v) {
		t.Fatal("missing license policy")
	}
	v.Schema.Actions[0] = action
	next := input
	next.Minimum = number(-1)
	if n := changes("test", []api.FieldSpec{input}, []api.FieldSpec{next}, true); len(n) != 0 {
		t.Fatal("widened input was incompatible")
	}
	if n := changes("test", []api.FieldSpec{input}, []api.FieldSpec{next}, false); len(n) != 1 {
		t.Fatal("widened output not detected")
	}
	next.Minimum = number(1)
	if n := Breaking(api.NodeSchema{Properties: []api.FieldSpec{input}}, api.NodeSchema{Properties: []api.FieldSpec{next}}); len(n) != 1 {
		t.Fatal("device report range narrowed", n)
	}
	next.Minimum = number(10.1)
	if fields([]api.FieldSpec{next}) || fields([]api.FieldSpec{input, input}) {
		t.Fatal("bad constraints")
	}
	e := api.NodeEndpoint{Label: "温控", Transport: "https", Host: "lab.local", Port: 443, Capabilities: []string{"action.adjust"}}
	if !Endpoints(v.Schema, nil, []api.NodeEndpoint{e}) {
		t.Fatal("valid endpoint")
	}
	for i := range 5 {
		bad := e
		switch i {
		case 0:
			bad.ID = "forged"
		case 1:
			bad.Host = "user:secret@host"
		case 2:
			bad.Port = 65536
		case 3:
			bad.Capabilities = []string{"action.adjust", "action.adjust"}
		case 4:
			bad.Capabilities = []string{"event.adjust"}
		}
		if Endpoints(v.Schema, nil, []api.NodeEndpoint{bad}) {
			t.Fatal("endpoint", i)
		}
	}
}

func TestObservationPolicies(t *testing.T) {
	level := api.FieldSpec{Key: "level", Type: "integer", Unit: "%", Minimum: number(0), Maximum: number(100), FreshSeconds: 15, Access: "licensed"}
	temp := api.FieldSpec{Key: "temp", Type: "number", Required: true, Unit: "℃"}
	schema := api.NodeSchema{Properties: []api.FieldSpec{level, temp}, Events: []api.EventSpec{{Key: "open", Fields: []api.FieldSpec{temp}}}, Actions: []api.ActionSpec{}}
	v := api.NodeType{Name: "探头", Kind: "device", Schema: schema}
	if !Definition(v) {
		t.Fatal("schema")
	}
	if p, ok := Report(schema, "property", "level", []byte("35")); !ok || p.FreshSeconds != 15 || !p.Licensed {
		t.Fatal(p)
	}
	if p, ok := Report(schema, "event", "open", []byte(`{"temp":2.5}`)); !ok || p.FreshSeconds != 120 || p.Licensed {
		t.Fatal(p)
	}
	for _, row := range [][3]string{
		{"property", "level", "101"}, {"property", "level", "35.1"}, {"property", "temp", "null"}, {"property", "other", "1"},
		{"property", "level", `1,"temp":32`}, {"event", "open", "{}"}, {"event", "open", `{"temp":2,"temp":4}`}, {"action", "open", "{}"},
	} {
		if _, ok := Report(schema, row[0], row[1], []byte(row[2])); ok {
			t.Fatal(row)
		}
	}
	old := schema
	old.Properties = []api.FieldSpec{level, temp}
	old.Events = []api.EventSpec{{Key: "open", Fields: []api.FieldSpec{temp}}}
	v.Schema.Properties[0].Access = "free"
	v.Schema.Events[0].FreshSeconds = 15
	if n := Breaking(old, v.Schema); len(n) != 2 {
		t.Fatal(n)
	}
	for _, n := range []int64{-1, 86401} {
		v.Schema.Events[0].FreshSeconds = n
		if Definition(v) {
			t.Fatal(n)
		}
	}
	v.Schema.Events[0].FreshSeconds = 0
	v.Schema.Events[0].Access = "system"
	if Definition(v) {
		t.Fatal("unknown policy")
	}
	v.Schema.Events[0].Access = ""
	v.Schema.Events[0].Fields[0].FreshSeconds = 10
	if Definition(v) {
		t.Fatal("nested policy")
	}
}

func TestExplicitActionConfirmation(t *testing.T) {
	field := api.FieldSpec{Key: "brightness", Type: "integer", Unit: "%", Required: true}
	action := api.ActionSpec{Key: "dim", Access: "free", Risk: "normal", Confirm: "brightness", Inputs: []api.FieldSpec{field}, Outputs: []api.FieldSpec{}}
	n := api.NodeType{Kind: "device", Name: "照明", Schema: api.NodeSchema{Properties: []api.FieldSpec{field}, Events: []api.EventSpec{}, Actions: []api.ActionSpec{action}}}
	if !Definition(n) {
		t.Fatal("matching field")
	}
	before := n.Schema
	action.Confirm = ""
	n.Schema.Actions = []api.ActionSpec{action}
	if len(Breaking(before, n.Schema)) != 1 {
		t.Fatal("missing breaking change")
	}
	n.Schema = before
	for _, bad := range []api.FieldSpec{{Key: "other", Type: "integer", Unit: "%", Required: true}, {Key: "brightness", Type: "integer", Unit: "%"}, {Key: "brightness", Type: "integer", Required: true}, {Key: "brightness", Type: "number", Unit: "%", Required: true}} {
		n.Schema.Actions[0].Inputs = []api.FieldSpec{bad}
		if Definition(n) {
			t.Fatal(bad)
		}
	}
}
