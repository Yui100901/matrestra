package app

import (
	"github.com/Yui100901/matrestra/api"
	"strings"
	"testing"
)

func TestObservationLine(t *testing.T) {
	for _, c := range []struct {
		quality, cause string
		status         int
		expected       string
	}{
		{"good", "", 200, "服务正常 · HTTP 200 · 采样有效 · status=200"},
		{"good", "status", 503, "状态码异常 · HTTP 503 · 采样有效 · status=503"},
		{"good", "", 503, "服务正常 · HTTP 503 · 采样有效 · status=503"},
		{"bad", "timeout", 0, "探测超时 · 采样失败"},
		{"unavailable", "", 0, "服务状态未知 · 无采样数据"},
	} {
		if text := observationLine(api.ServiceObservation{Status: c.status, Cause: c.cause, Quality: c.quality}); !strings.Contains(text, c.expected) {
			t.Fatal(text)
		}
	}
}
