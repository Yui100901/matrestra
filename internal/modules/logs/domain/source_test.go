package domain

import (
	"github.com/Yui100901/matrestra/api"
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
