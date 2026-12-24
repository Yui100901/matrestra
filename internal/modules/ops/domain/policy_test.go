package domain

import "testing"

func TestRelative(t *testing.T) {
	for _, p := range []string{"..", "/etc/passwd", "a//b", "a/../b", "a/.", "a\\b", "a\nb", ".tmp", "a:*", "../x"} {
		if Relative(p) {
			t.Fatal(p)
		}
	}
	if !Relative("app/a.conf") {
		t.Fatal("valid")
	}
}
