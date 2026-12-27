package domain

import "testing"

func TestEnvironmentFile(t *testing.T) {
	vars := map[string]string{
		"NODE_ENV": "production",
		"app":      " a # ' \" \n b \\ $(touch /tmp/sample) `date` ",
		"EMPTY":    "",
	}
	want := "EMPTY=\"\"\nNODE_ENV=\"production\"\napp=\" a # ' \\\" \n b \\\\ \\$(touch /tmp/sample) \\`date\\` \"\n"
	if got, ok := EnvironmentFile(vars); !ok || got != want {
		t.Fatalf("unexpected environment: %q", got)
	}
	for _, name := range []string{"", "PATH", "MATRESTRA_OUTPUT", "api_token", "ENV", "LD_PRELOAD", "bad\nkey"} {
		if _, ok := EnvironmentFile(map[string]string{name: "test"}); ok {
			t.Error("unsafe name", name)
		}
	}
}
