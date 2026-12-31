package device

import (
	"math"
	"testing"
)

func TestDiagnosticWireLimits(t *testing.T) {
	var q DiagnosticRequest
	for _, raw := range []string{`{"mode":"pull","script":"x"}`, `{"mode":"start","id":"short"}`, `{"mode":"pull","result":{}}`, `{"mode":"query","id":"!"}`} {
		q = DiagnosticRequest{}
		if Decode([]byte(raw), &q) == nil && q.Valid() {
			t.Fatal("invalid request")
		}
	}
	for _, p := range []float64{-1, 100.1, math.NaN(), math.Inf(1)} {
		r := DiagnosticResult{Status: "success", Percent: &p}
		if r.Valid("disk") {
			t.Fatal("out of range")
		}
	}
	for _, release := range []string{"", "1", "Linux 6.5", "6.5.1-custom", "6.1\n", "1.2.3.4.5.6"} {
		if (DiagnosticResult{Status: "success", System: "linux", Release: release}).Valid("kernel") {
			t.Fatal("invalid version")
		}
	}
	seconds := int64(15)
	if (DiagnosticResult{Status: "failed", Seconds: &seconds}).Valid("uptime") || (DiagnosticResult{Status: "success", Seconds: &seconds}).Valid("disk") {
		t.Fatal("unrelated fields")
	}
}
