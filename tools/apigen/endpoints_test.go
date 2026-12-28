package main

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
)

func TestEndpointConflicts(t *testing.T) {
	if err := validateEndpoints(api.Endpoints); err != nil {
		t.Fatal(err)
	}
	base := api.Endpoint{Name: "list", Method: "GET", Path: "/items"}
	for _, tc := range []struct {
		entry api.Endpoint
		want  string
	}{
		{base, "duplicate endpoint name"},
		{api.Endpoint{Name: "list", Method: "GET", Path: "/other"}, "duplicate endpoint name"},
		{api.Endpoint{Name: "other", Method: "GET", Path: "/items"}, "duplicate endpoint route"},
		{api.Endpoint{Name: "save", Method: "POST", Path: "/items"}, ""},
	} {
		err := validateEndpoints([]api.Endpoint{base, tc.entry})
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("second entry %+v: %v, want %q", tc.entry, err, tc.want)
		}
	}
}
