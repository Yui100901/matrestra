package module

import (
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	a := Definition{ID: "a", Requires: []string{"b"}, Optional: []string{"addon"}}
	b := Definition{ID: "b", Tables: []string{"items"}}
	c := Definition{ID: "example", Requires: []string{"a"}}
	for _, tc := range []struct {
		defs []Definition
		want string
	}{
		{[]Definition{a, b, c}, "bae"}, // Example added without changing the kernel
		{[]Definition{a, b}, "ba"},
		{[]Definition{b}, "b"},
	} {
		ordered, err := Resolve(tc.defs)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, d := range ordered {
			got += d.ID[:1]
		}
		if got != tc.want {
			t.Errorf("order %s", got)
		}
	}
	for _, tc := range []struct {
		defs []Definition
		want string
	}{
		{[]Definition{a}, "a -> b"},
		{[]Definition{a, {ID: "b", Requires: []string{"a"}}}, "cycle"},
		{[]Definition{b, b}, "duplicate"},
		{[]Definition{b, {ID: "e", Tables: []string{"items"}}}, "owned"},
	} {
		if _, err := Resolve(tc.defs); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("got %v, need %s", err, tc.want)
		}
	}
}
func TestInvalidMetadata(t *testing.T) {
	for _, s := range []string{`{}`, `{"id":"a","provides":["one"],"unknown":true}`, `{"id":"a","provides":["one","one"]}`, `{"id":"a","provides":["one"]}{}`, `{"id":"a","provides":["one"],"requires":["b"],"optional":["b"]}`} {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestPermissionManifest(t *testing.T) {
	point := `{"id":"lab.read","label":"读取","scope":"space","policy":"ordinary","risk":"normal","version":1,"requires":[],"duties":[]}`
	manifest := func(p string) []byte {
		return []byte(`{"id":"lab","provides":["one"],"entries":[{"kind":"permission","name":"read","permission":"lab.read"}],"permissions":[` + p + `]}`)
	}
	if _, err := Parse(manifest(point)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"", point + "," + point, strings.Replace(point, "lab.read", "foreign.read", 1), strings.Replace(point, "ordinary", "", 1),
		strings.Replace(point, "normal", "unknown", 1), strings.Replace(point, "space", "object", 1),
		strings.Replace(point, "[]", `["lab.read"]`, 1), strings.Replace(point, "[]", `["lab.unknown"]`, 1),
	} {
		if _, err := Parse(manifest(bad)); err == nil {
			t.Fatal("accepted invalid manifest", bad)
		}
	}
}
