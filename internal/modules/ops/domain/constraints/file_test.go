package constraints

import (
	"strings"
	"testing"
)

func TestFileSyntax(t *testing.T) {
	for _, tc := range []struct {
		format  string
		content string
		valid   bool
	}{
		{"", "", true},
		{"", strings.Repeat("x", 16384), true},
		{"", strings.Repeat("文", 6000), false},
		{"", "one\x00two", false},
		{"", "\xff", false},
		{"other", "ok", false},
		{"JSON", "", false},
		{"JSON", "{\"port\": 1,}", false},
		{"JSON", "[NaN]", false},
		{"JSON", "true false", false},
		{"JSON", "{\"port\": 1234}\n", true},
		{"INI", "\r\n; comment\r\n# comment\n", false},
		{"INI", "flag=\n[ group ] ; note\nflag : value\n[second]\nflag=other", true},
		{"INI", "flag=1\n flag : 2", false},
		{"INI", "[one]\na=1\n[ one ]\na:2", false},
		{"INI", "[one] tail\na=1", false},
		{"INI", "[ ]\na=1", false},
		{"INI", "[bad\na=1", false},
		{"INI", "key[part]=1", false},
		{"INI", ":missing", false},
		{"INI", "plain line", false},
	} {
		if ValidFile(tc.content, tc.format) != tc.valid {
			t.Errorf("%s %q", tc.format, tc.content[:min(80, len(tc.content))])
		}
	}
}
