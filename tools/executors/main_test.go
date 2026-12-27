package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A transport, store or schedule dependency is a controller concern. In
// particular, importing the scheduling domain would silently ship SQLite
// with every log read. Check the packages, not a toolchain-dependent size.
func TestStaticTargetDependencies(t *testing.T) {
	for _, p := range programs {
		t.Run(p.command, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", "../../cmd/"+p.command)
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatal(err, string(out))
			}
			for _, dep := range strings.Fields(string(out)) {
				if strings.HasPrefix(dep, "modernc.org/sqlite") || dep == "golang.org/x/crypto/ssh" || strings.Contains(dep, "/internal/platform/store") || strings.Contains(dep, "/internal/platform/work") || strings.HasSuffix(dep, "/tools/executors/pack") {
					t.Errorf("controller dependency linked into target: %s", dep)
				}
			}
		})
	}
}
