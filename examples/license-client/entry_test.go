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

// Simulate the service having recorded the request while its reply was
// lost. Reading a binding afterwards cannot tell us which Key created it.
func TestKeyEntryAfterLostReply(t *testing.T) {
	original := device.SoftwareRef{InstallationID: "install", ReleaseID: "release"}
	for _, tc := range []struct {
		name  string
		ref   device.SoftwareRef
		key   string
		reuse bool
	}{
		{"same input", original, "first", true},
		{"replacement key", original, "second", false},
		{"another installation", device.SoftwareRef{InstallationID: "next", ReleaseID: "release"}, "first", false},
		{"new release", device.SoftwareRef{InstallationID: "install", ReleaseID: "next"}, "first", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var e keyEntry
			var saved string
			activate := func(_ context.Context, in device.Activation) (device.Activated, error) {
				if saved == "" {
					saved = in.RequestID
					return device.Activated{}, terminal.ErrTransport
				}
				if saved == in.RequestID && (in.Key != "first" || in.SoftwareRef != original) {
					return device.Activated{}, terminal.Rejection{Code: device.Conflict}
				}
				if in.RequestID == "" || (saved == in.RequestID) != tc.reuse {
					t.Fatal("incorrect request reference")
				}
				return device.Activated{BindingID: "bound"}, nil
			}
			if _, err := e.submit(t.Context(), original, "first", "", activate); err != terminal.ErrTransport || saved == "" {
				t.Fatal("lost reply was not simulated")
			}
			// A mistyped key is rejected independently of the original request.
			var rejected string
			_, err := e.submit(t.Context(), original, "typo", "", func(_ context.Context, in device.Activation) (device.Activated, error) {
				rejected = in.RequestID
				return device.Activated{}, terminal.Rejection{Code: device.BusinessDenied}
			})
			if err == nil || rejected == "" || rejected == saved {
				t.Fatal("mistyped key reused a pending request")
			}
			v, err := e.submit(t.Context(), tc.ref, tc.key, "", activate)
			if err != nil || v.BindingID != "bound" || e != (keyEntry{}) {
				t.Fatal("could not complete activation on the first retry")
			}
		})
	}
}
