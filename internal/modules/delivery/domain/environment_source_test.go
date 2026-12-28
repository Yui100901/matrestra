package domain

import (
	"maps"
	"strings"
	"testing"
)

func TestParseEnvironment(t *testing.T) {
	raw := "\ufeff# staging\r\nexport REGION = east\r\nREGION= west # wins\nEMPTY=\nNOTE='a #b\nc'\nLINES=\"a\\nb\" # ok\nFLAG=$(touch none)"
	want := map[string]string{"REGION": "west", "EMPTY": "", "NOTE": "a #b\nc", "LINES": "a\nb", "FLAG": "$(touch none)"}
	if got, ok := ParseEnvironment([]byte(raw)); !ok || !maps.Equal(got, want) {
		t.Fatal(got, ok)
	}
	for _, s := range []string{"PATH=/tmp", "APP=bad\x00", "TYPE=\xff", "LD_PRELOAD=x", "GIT_TRACE=1", "MATRESTRA_OUTPUT=path", "AUTH_TOKEN=x", "DB_PASSWORD=s", "A=\x24{B}", "FOO='bad", "A=\"x\"tail", "echo hello", "__proto__=x", "A=" + strings.Repeat("x", 4097), strings.Repeat("#", MaxEnvironmentFile+1)} {
		if _, ok := ParseEnvironment([]byte(s)); ok {
			t.Fatalf("accepted unsafe input (length %d)", len(s))
		}
	}
}
