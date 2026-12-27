package domain

import (
	"github.com/Yui100901/matrestra/api"
	"strings"
	"testing"
)

func TestOnlyBoundedSources(t *testing.T) {
	for _, p := range []string{"/var/log/../etc/shadow", "/tmp/example", "/var/log/foo;bar", "/var/log/.hidden", "/var/log/", "/var/log//a"} {
		if Valid(api.LogSource{Name: "file", Kind: "file", Target: "host", Selector: p}) {
			t.Fatal(p)
		}
	}
	if !Valid(api.LogSource{Name: "file", Kind: "file", Target: "host", Selector: "/var/log/app/main.log"}) {
		t.Fatal("file")
	}
	for _, p := range []string{"--system", "ssh.*", "a.service --all", "ssh\n.service"} {
		if Valid(api.LogSource{Name: "unit", Kind: "journal", Target: "host", Selector: p}) {
			t.Fatal(p)
		}
	}
	for _, s := range []string{"a=b token=example", "password: example", "abc\x1b[1m", "https://user:pass@example.org", "-----BEGIN OPENSSH PRIVATE KEY-----", "api_key=example", "cookie=example"} {
		if Redact(s) != "[已脱敏]" {
			t.Fatal(s)
		}
	}
}

func TestTaskTargetAndCollectorConsent(t *testing.T) {
	for _, id := range []string{"", " ", "a b", ".first", "示例 错误编号", strings.Repeat("a", 65)} {
		if Valid(api.LogSource{Name: "任务", Kind: "task", Target: id}) {
			t.Fatal("invalid task target", id)
		}
	}
	for _, id := range []string{"1", "a.b_c-d", strings.Repeat("A", 64)} {
		if !Valid(api.LogSource{Name: "任务", Kind: "task", Target: id}) {
			t.Fatal("valid task target", id)
		}
	}
	v := api.LogSource{Name: "事件", Kind: "device", Target: "sensor", Selector: "logs", NotifyCollector: true}
	if Valid(v) {
		t.Fatal("disabled source accepted notifications")
	}
	v.Enabled = true
	if !Valid(v) {
		t.Fatal("device notification")
	}
	v.Kind = "container"
	v.Selector = strings.Repeat("a", 64)
	if Valid(v) {
		t.Fatal("non-device notification")
	}
	v.NotifyCollector = false
	if !Valid(v) {
		t.Fatal("full container ID")
	}
	for _, id := range []string{"web", v.Selector[:12], v.Selector + "f", strings.Repeat("A", 64), strings.Repeat("z", 64)} {
		v.Selector = id
		if Valid(v) {
			t.Fatal("mutable or invalid container selector")
		}
	}
}

func TestContainerNameSelector(t *testing.T) {
	src := api.LogSource{Name: "web", Kind: "container", Target: "deploy", Selector: "name:orders.front-1"}
	if !Valid(src) {
		t.Error("explicit name rejected")
	}
	for _, bad := range []string{"name:", "name:--all", "name:foo?args", "name:foo/../bar", "name:" + strings.Repeat("a", 121)} {
		src.Selector = bad
		if Valid(src) {
			t.Error(bad)
		}
	}
}
