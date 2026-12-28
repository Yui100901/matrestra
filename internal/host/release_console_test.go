//go:build delivery || complete

package host

import (
	"os"
	"testing"
)

// Verify the project workspace using the real role, graph and delivery handlers.
func TestReleaseConsole(t *testing.T) {
	tag := os.Getenv("MATRESTRA_TEST_RELEASE_WEB")
	if tag == "" {
		t.Skip("requires a built console, Node and Chrome")
	}
	if tag != "delivery" && tag != "complete" {
		t.Fatal("unknown assembly")
	}
	t.Run("definition saves", func(t *testing.T) { deliverySavesConsole(t, tag) })
	t.Run("cross project template", func(t *testing.T) { crossProjectTemplateConsole(t, tag) })
	t.Run("graph resources", func(t *testing.T) { graphResourcesConsole(t, tag) })
	t.Run("single deployment retry", func(t *testing.T) { singleDeployRetryConsole(t, tag) })
	t.Run("service release", func(t *testing.T) { serviceReleaseConsole(t, tag) })
}
