package runner

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestCommandOptionsAndFrozenCompatibility(t *testing.T) {
	old, err := New("", `{"clock":["/usr/bin/date","-u"]}`, false)
	if err != nil {
		t.Fatal(err)
	}
	legacy, _ := json.Marshal(struct {
		Root      string
		Commands  map[string][]string
		Lifecycle bool
	}{old.Root, old.Commands, old.Lifecycle})
	sum := sha256.Sum256(legacy)
	if old.Version() != hex.EncodeToString(sum[:]) {
		t.Fatal("existing plans would be invalidated")
	}
	if info := old.Catalog()[0]; info.ID != "clock" || info.ReadOnly || info.TimeoutSeconds != 8 {
		t.Fatal("unclassified extension must require confirmation")
	}
	config := `{"clock":{"args":["/usr/bin/date"], "description":"核对当前时间", "readOnly":true,
		"timeoutSeconds":3, "presets":[{"id":"utc","label":"世界时","args":["-u"]}]}}`
	policy, err := New("", config, false)
	if err != nil || len(policy.Catalog()) != 4 {
		t.Fatal("invalid catalog", err)
	}
	if args, timeout := policy.arguments("clock", "utc"); !slices.Equal(args, []string{"/usr/bin/date", "-u"}) || timeout != 3 {
		t.Fatal("wrong fixed arguments", args, timeout)
	}
	if args, _ := policy.arguments("clock", "other"); args != nil {
		t.Fatal("unregistered parameter")
	}
	raw, _ := json.Marshal(policy.Catalog())
	if strings.Contains(string(raw), "/usr/bin") || strings.Contains(string(raw), "-u") {
		t.Fatal("exposed raw command arguments")
	}
	for _, bad := range []string{
		strings.Replace(config, "clock", "kernel", 1), strings.Replace(config, "/usr/bin/date", "date", 1),
		strings.Replace(config, "timeoutSeconds", "timeout", 1), strings.Replace(config, ":3", ":99", 1),
		strings.Replace(config, "核对当前时间", "token=secret", 1), strings.Replace(config, "-u", `-u\n`, 1),
		strings.Replace(config, "utc", "not an id", 1), `{"clock":null}`, `{"clock":[]}`,
	} {
		if _, err := New("", bad, false); err == nil {
			t.Fatal("unvalidated policy")
		}
	}
}

func TestOnlyBuiltinsUseShell(t *testing.T) {
	cfg, err := New("", `{"custom":{"args":["/usr/bin/uname","-sr"],"readOnly":true,"description":"custom"}}`, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range cfg.Names() {
		args, timeout := cfg.arguments(id, "")
		if simple(id, "", args, timeout) != (id != "custom") ||
			simple(id, "extra", args, timeout) || simple(id, "", args, 1) ||
			simple(id, "", append(args, "-a"), timeout) {
			t.Fatal("wrong transport for", id)
		}
	}
	if simple("kernel", "", nil, 8) || simple("unknown", "", nil, 8) {
		t.Fatal("empty argv routed to shell")
	}
}
