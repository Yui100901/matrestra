package domain

import (
	"encoding/json"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestArgumentsRequireAClosedScalarMapping(t *testing.T) {
	min, max := 0.0, 100.0
	level := api.FieldSpec{Key: "level", Type: "integer", Required: true, Minimum: &min, Maximum: &max, Unit: "%"}
	brightness := level
	brightness.Key = "brightness"
	source, dest := []api.FieldSpec{level}, []api.FieldSpec{brightness}
	link := api.SceneArgument{Key: "brightness", From: "level"}
	for _, bad := range [][]api.SceneArgument{nil, {link, link}, {{Key: "brightness", From: "level", LiteralJSON: "0"}}, {{Key: "brightness", LiteralJSON: "101"}}, {{Key: "brightness", LiteralJSON: "[1]"}}, {{Key: "target", From: "level"}}} {
		if Arguments(bad, source, dest) {
			t.Fatal("unsafe mapping", bad)
		}
	}
	if !Arguments([]api.SceneArgument{link}, source, dest) {
		t.Fatal("valid mapping")
	}
	value, ok := Map([]api.SceneArgument{link}, map[string]json.RawMessage{"level": []byte("0"), "outside": []byte("42")}, dest)
	if !ok || value != `{"brightness":0}` {
		t.Fatal(value, ok)
	}
	source[0].Maximum = nil
	if Arguments([]api.SceneArgument{link}, source, dest) || Subset(dest, []api.FieldSpec{{Key: "brightness", Type: "integer", Unit: "%", Required: true}}) {
		t.Fatal("widened range")
	}
}

func TestRoleAndDeviceCompatibility(t *testing.T) {
	spec := api.ActionSpec{Key: "dim", Risk: "normal"}
	typ := api.NodeType{Kind: "device", ID: "a", Version: 2, Schema: api.NodeSchema{Actions: []api.ActionSpec{spec}}}
	r := api.SceneRole{Key: "lamps", TypeID: "a", Capability: 2, Count: 1, Fields: []string{"action.dim"}}
	if !Compatible(r, typ) {
		t.Fatal("valid role")
	}
	for _, n := range []api.NodeType{{Kind: "device", ID: "a", Version: 1, Schema: typ.Schema}, {Kind: "device", ID: "b", Version: 2, Schema: typ.Schema}, {Kind: "device", ID: "a", Version: 2}, {Kind: "server", ID: "a", Version: 2, Schema: typ.Schema}} {
		if Compatible(r, n) {
			t.Fatal("wrong device accepted", n)
		}
	}
	typ.Schema.Actions[0].Risk = "high"
	if Compatible(r, typ) {
		t.Fatal("high risk action delegated")
	}
}
