package main

import (
	"context"
	"testing"

	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

func TestKeyEntryRetainsOnlyUncertainRequest(t *testing.T) {
	var entry keyEntry
	ref := device.SoftwareRef{InstallationID: "i", ReleaseID: "r"}
	submit := func(request string, outcome error) string {
		t.Helper()
		var sent string
		_, err := entry.submit(t.Context(), ref, "user-input", request, func(ctx context.Context, in device.Activation) (device.Activated, error) {
			if in.SoftwareRef != ref || in.Key != "user-input" || len(in.RequestID) < 12 || in.RequestID == in.Key {
				t.Fatal("missing activation reference")
			}
			sent = in.RequestID
			return device.Activated{}, outcome
		})
		if err != outcome || sent == "" {
			t.Fatal("unexpected activation outcome")
		}
		return sent
	}
	last := submit("", terminal.ErrTransport)
	if supplied := "caller-request"; submit(supplied, nil) != supplied {
		t.Fatal("explicit request changed")
	}
	for _, err := range []error{terminal.ErrSession, terminal.Rejection{Code: device.Unavailable}, nil} {
		if submit("", err) != last {
			t.Fatal("unknown result lost its request ID")
		}
	}
	rejected := submit("", terminal.Rejection{Code: device.BusinessDenied})
	next := submit("", nil)
	if rejected == last || next == rejected || entry.pending != "" {
		t.Fatal("completed attempt was reused")
	}
}
