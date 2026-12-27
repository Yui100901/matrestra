package acceptance

import (
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

// The loopback SSH endpoint rejects exec channels. Only forwarding to
// this test daemon is possible, including during cursor resumption.
func TestLogs(t *testing.T) {
	c := connect(t)
	app := executable(t, "logs")
	image := build(t, c, app, domain.Sum(app))
	for _, tty := range []bool{false, true} {
		args := []string{"create", "--network=none", "--read-only", "--cap-drop=ALL", "--log-driver=json-file"}
		if tty {
			args = append(args, "--tty")
		}
		id := docker(t, append(args, image)...)
		t.Cleanup(func() { docker(t, "rm", "-f", id) })
		var pos engine.LogPosition
		for range 2 {
			docker(t, "start", id)
			if docker(t, "wait", id) != "0" {
				t.Fatal("fixture failed")
			}
			page, err := c.Logs(t.Context(), id, pos)
			if err != nil || page.Gap || page.More || len(page.Lines) != 2 || page.Lines[0].Text != "first" || page.Lines[1].Text != "second" {
				t.Fatal("bad log page", tty, page, err)
			}
			pos = page.Next
			repeat, err := c.Logs(t.Context(), id, pos)
			if err != nil || repeat.Gap || repeat.More || len(repeat.Lines) != 0 || repeat.Next != pos {
				t.Fatal("replayed log", tty, repeat, err)
			}
		}
	}
}
