package runner

import (
	"strings"
	"testing"
)

func TestSessionBoundedProgressAndReceipt(t *testing.T) {
	var signals []bool
	stop := func(v bool) { signals = append(signals, v) }
	count := 0
	result, err := readFrames(strings.NewReader(`{"output":"start\n"}{}{"result":{"status":"stopped","exit":-1}}`), stop, func(out, err string) bool {
		count++
		return false
	})
	if err != nil || count != 1 || len(signals) != 2 || !signals[0] || signals[1] || result.Status != "stopped" {
		t.Fatal("stop handshake", result, err)
	}
	for _, bad := range []string{
		`{"output":"partial"}`, `{"output":"abc\n"}`,
		`{"result":{"status":"stopped","exit":-1}}`, `{"result":{"status":"success"}}{}`,
		`{"unknown":true}`, `null`, strings.Repeat("{}", 48),
		`{"output":"` + strings.Repeat("x", 16385) + `\n"}`,
	} {
		if _, err := readFrames(strings.NewReader(bad), stop, func(string, string) bool { return true }); err == nil {
			t.Fatal("accepted invalid stream")
		}
	}
}
