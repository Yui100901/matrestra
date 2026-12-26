//go:build iot || rooms || complete

package host

import (
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

func TestBusinessSearchClientsAndScenes(t *testing.T) {
	h := clientDevices(t)
	app := h.tablet(t)
	def, template := h.lamp(t)
	lamp := addNode(t, nodeService(h.roleLab), h.ctx, def, "设备甲")
	room := h.room(t, template, "东侧会议室", h.link(t, lamp, template.Roles[0]))
	r := &search.Registry{Runtime: h.runtime()}
	r.RegisterNames("projects", h.service.ProjectNames)
	r.Register("clients", h.registry.FindClients, "client")
	r.Register("scenes", h.ops.FindScenes, "scene")
	row := lookup(t, r, h.ctx, api.ResourceQuery{Keyword: "东侧 会议中心"}, 1).Items[0]
	if row.ID != room.ID || row.ParentID != room.ProjectID {
		t.Fatal(row)
	}
	client := lookup(t, r, h.ctx, api.ResourceQuery{Keyword: "平板"}, 1).Items[0]
	if client.ID != app.ID || client.Status != "enabled" {
		t.Fatal(client)
	}
	lookup(t, r, h.ctx, api.ResourceQuery{Keyword: "com.example.tablet"}, 0)
	for i, point := range []string{"projects.read", "scenes.read"} {
		_, viewer, _ := h.operator(t, []string{"onlyprojects", "onlyscenes"}[i], point)
		lookup(t, r, viewer, api.ResourceQuery{Keyword: "东侧"}, 0)
		lookup(t, r, viewer, api.ResourceQuery{Keyword: app.ID}, 0)
	}
}
