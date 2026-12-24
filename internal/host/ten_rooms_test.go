//go:build rooms || complete

package host

import (
	"testing"

	"github.com/Yui100901/matrestra/protocol/control"
)

// TestOpenTenRooms exercises the A1 acceptance fixture. Both build tags
// use disposable databases and signed loopback HTTPS devices.
func TestOpenTenRooms(t *testing.T) {
	h := tenRooms(t)
	one, two := &h.rooms[0], &h.rooms[1]
	tablet := h.delegate(t, one, "tablet", true)
	wall := h.delegate(t, two, "wall", false)
	for _, p := range []struct {
		c                  roomClient
		r, other           *classroom
		fields, operations int
	}{{tablet, one, two, 2, 2}, {wall, two, one, 1, 1}} {
		own := "/open/v1/instances/" + p.r.instance.ID
		foreign := "/open/v1/instances/" + p.other.instance.ID
		var catalog control.Catalog
		var props control.Properties
		h.open(t, p.c.token, own+"/operations", "", "").expect(t, 200, &catalog)
		h.open(t, p.c.token, own+"/properties", "", "").expect(t, 200, &props)
		if len(catalog.Operations) != p.operations || len(props.Properties) != p.fields {
			t.Fatal("application projection")
		}
		h.open(t, p.c.token, foreign+"/operations", "", "").expect(t, 403, nil)
		h.open(t, p.c.token, foreign+"/properties", "", "").expect(t, 403, nil)
		h.open(t, p.c.token, openPath(p.other.dim), "wrong", `{"brightness":35}`).expect(t, 403, nil)
		for _, op := range []string{openPath(p.r.hot), openPath(p.r.cool)} {
			h.open(t, p.c.token, op, "forged", "{}").expect(t, 403, nil)
		}
	}
	h.subscribe(t, wall.token, "", 403)
	h.open(t, wall.token, openPath(two.meeting), "forged", "{}").expect(t, 403, nil)
	h.open(t, tablet.token, openPath(one.dim), "high", `{"brightness":71}`).expect(t, 400, nil)
	h.open(t, wall.token, openPath(two.dim), "high", `{"brightness":41}`).expect(t, 400, nil)
	noCommand(t, one.front)
	noCommand(t, two.front)
	h.thermal(t, tablet)
	h.lighting(t, tablet, wall)
}
