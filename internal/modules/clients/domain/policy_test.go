package domain

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/protocol/control"
)

func TestRedirectAndKind(t *testing.T) {
	for _, uri := range []string{"com.example.tablet:/oauth/callback", "https://room.example.org/callback", "http://127.0.0.1:8080/finish", "http://[::1]:5187/return"} {
		if !Registration(api.ClientRegistration{Name: "会议", Kind: "public", RedirectURI: uri}) {
			t.Fatal(uri)
		}
	}
	for _, uri := range []string{"", "javascript:alert(1)", "data:text/plain,a", "file:///tmp/key", "https://*/*", "https://a@b.org/c", "https://host/%23", "https://host/b/../c", "https://evil/#", "https://example.test/?code=x", "https://a\n/c", "https://a\\b/c", "https://a:/", "https://x:88888/", "http://example.org/a", "http://localhost:1234/", "http://127.0.0.1/", "http://127.0.0.1.example.org:1234/", "app:/foo", "com.example://host/path", "com.example:///path"} {
		if control.Redirect(uri) {
			t.Fatal(uri)
		}
	}
}

func TestNarrowScope(t *testing.T) {
	n := float64(90)
	f := api.FieldSpec{Key: "level", Type: "integer", Required: true, Maximum: &n, Unit: "%"}
	o := api.SceneOperation{Ref: api.OperationRef{Key: "dim", Version: 1}, Source: "APP", Inputs: []api.FieldSpec{f, {Key: "soft", Type: "boolean"}}}
	m := float64(50)
	f.Maximum = &m
	want := api.ClientOperation{Key: "dim", Version: 1, Inputs: []api.FieldSpec{f}}
	if !Operation(want, o) {
		t.Fatal("narrowed")
	}
	for _, change := range []func(*api.FieldSpec){
		func(v *api.FieldSpec) { v.Required = false },
		func(v *api.FieldSpec) { v.Unit = "C" },
		func(v *api.FieldSpec) { v.Maximum = nil },
		func(v *api.FieldSpec) { v.Key = "device" },
		func(v *api.FieldSpec) { v.Type = "number" },
	} {
		bad := f
		change(&bad)
		want.Inputs = []api.FieldSpec{bad}
		if Operation(want, o) {
			t.Fatal("widening", bad)
		}
	}
	want.Inputs = nil
	if Operation(want, o) {
		t.Fatal("omitted requirement")
	}
	want.Inputs = []api.FieldSpec{f}
	want.Outputs = []string{"extra"}
	if Operation(want, o) {
		t.Fatal("extra result")
	}
}
