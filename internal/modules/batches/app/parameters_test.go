package app

import (
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestBatchParameterProjection(t *testing.T) {
	schema := []api.FieldSpec{{Key: "speed", Type: "number", Unit: "km/h"}, {Key: "note", Type: "string"}, {Key: "power", Type: "boolean"}}
	other := slices.Clone(schema)
	other[0].Unit = "m/s"
	raw := `{"speed":9.50,"note":"keep out of summary","power":false}`
	want := []api.BatchParameter{{Key: "note"}, {Key: "power", Value: "false"}, {Key: "speed", Value: "9.50", Unit: "km/h"}}
	if got := parameters(raw, [][]api.FieldSpec{schema, schema}); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	want[2].Unit, want[2].Mixed = "", true
	if got := parameters(raw, [][]api.FieldSpec{schema, other}); !slices.Equal(got, want) {
		t.Fatal(got)
	}
	if got := parameters(raw, nil); got != nil {
		t.Fatal(got)
	}
}
