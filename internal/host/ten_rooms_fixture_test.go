//go:build rooms || complete

package host

import (
	"fmt"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	"github.com/Yui100901/matrestra/internal/modules/events"
	journal "github.com/Yui100901/matrestra/internal/modules/events/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/module"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/Yui100901/matrestra/sdk/terminal"
)

type classroom struct {
	instance                api.SceneInstance
	sensor                  api.Node
	probe, front, side, fan *terminal.Client
	hot, cool, meeting, dim api.SceneOperation
}

type floorLab struct {
	*clientWeb
	advance func(time.Duration)
	worker  *work.Worker
	journal *journal.Service
	graph   api.GraphRef
	layout  api.SceneTemplate
	light   api.NodeType
	rooms   [10]classroom
	send    terminal.Transport
}

// The window owns continuous time and hysteresis. Its two transitions and
// the tablet action enter different ports of the same immutable graph.
func floorGraph() api.GraphDraft {
	var d api.GraphDraft
	for _, path := range []struct{ entry, end, source string }{{"hot", "start_fan", "RESOURCE_EVENT"}, {"cool", "stop_fan", "RESOURCE_EVENT"}, {"meeting", "set_lights", "APP"}} {
		d.Nodes = append(d.Nodes, api.GraphNode{ID: path.entry, Type: "engine.start", Version: 1, Sources: []string{path.source}}, api.GraphNode{ID: path.end, Type: "engine.end", Version: 1})
		d.Edges = append(d.Edges, api.GraphEdge{From: path.entry, To: path.end})
	}
	return d
}

func portEffect(end, role, action, key, value string) api.SceneEffect {
	return api.SceneEffect{End: end, Role: role, Action: action, Inputs: []api.SceneArgument{{Key: key, LiteralJSON: value}}}
}

func (h *floorLab) publishRoom(t *testing.T, r *classroom, version int64) {
	t.Helper()
	flow := func(entry, source string) api.SceneOperation {
		o := sceneFlow(r.instance.ID, h.graph, entry)
		o.BindingRevision = r.instance.Revision
		o.Ref.Version = version
		o.Entry, o.Source = entry, source
		return o
	}
	fan := func(entry, kind, end, value string) api.SceneOperation {
		o := flow(entry, "RESOURCE_EVENT")
		o.Trigger = &api.SceneTrigger{Role: "probe", Field: "property.temperature", Kind: kind}
		o.Effects = []api.SceneEffect{portEffect(end, "fan", "switch", "running", value)}
		return h.publish(t, o)
	}
	r.hot = fan("hot", "sustained", "start_fan", "true")
	r.cool = fan("cool", "recovery", "stop_fan", "false")
	meeting := flow("meeting", "APP")
	meeting.Name = "会议模式"
	meeting.Effects = []api.SceneEffect{portEffect("set_lights", "front", "dim", "brightness", "65"), portEffect("set_lights", "side", "dim", "brightness", "30")}
	r.meeting = h.publish(t, meeting)
	dim := dimOperation(h.layout, r.instance)
	dim.Ref.Version = version
	dim.Name, dim.Source, dim.Effects[0].Role = "单次调光", "APP", "front"
	r.dim = h.publish(t, dim)
}

func tenRooms(t *testing.T) *floorLab {
	t.Helper()
	room := combinedRoom(t, []module.Bundle{events.Bundle}, append(clientRights(), "telemetry.read", "events.read", "events.subscribe", "events.manage")...)
	base := withClients(room)
	h := &floorLab{clientWeb: base.serveClient(t), advance: base.wireClock(), worker: work.NewWorker(base.bus), journal: eventService(base.runtime())}
	h.send = h.sender(t)
	attachEventRules(h.journal, startup{ports: &featurePorts{scenes: h.ops}})
	h.journal.Register(h.worker)
	h.worker.OnError = func(err error) { t.Error("journal", err) }
	h.graph = publishGraph(t, h.ops.Graphs.(*graphs.Service), h.ctx, floorGraph())
	probe := h.deviceType(t, api.NodeType{Name: "温度探头", Kind: "device", Schema: api.NodeSchema{Events: []api.EventSpec{}, Actions: []api.ActionSpec{}, Properties: []api.FieldSpec{{Key: "temperature", Type: "number", Unit: "℃", FreshSeconds: 120}}}})
	lamp := sensorDefinition().Schema
	h.light = h.deviceType(t, api.NodeType{Name: "照明", Kind: "device", Schema: api.NodeSchema{Properties: []api.FieldSpec{lamp.Properties[1]}, Events: []api.EventSpec{}, Actions: []api.ActionSpec{lamp.Actions[1]}}})
	fan := h.deviceType(t, api.NodeType{Name: "风机", Kind: "device", Schema: api.NodeSchema{
		Events: []api.EventSpec{}, Properties: []api.FieldSpec{{Key: "running", Type: "boolean"}},
		Actions: []api.ActionSpec{{Key: "switch", Risk: "normal", Access: "free", Confirm: "running", Outputs: []api.FieldSpec{}, Inputs: []api.FieldSpec{{Key: "running", Type: "boolean", Required: true}}}},
	}})
	roles := []api.SceneRole{
		{Key: "probe", Count: 1, TypeID: probe.ID, Capability: probe.Version, Fields: []string{"property.temperature"}},
		{Key: "front", Count: 1, TypeID: h.light.ID, Capability: h.light.Version, Fields: []string{"property.brightness", "action.dim"}},
		{Key: "side", Count: 2, TypeID: h.light.ID, Capability: h.light.Version, Fields: []string{"action.dim"}},
		{Key: "fan", Count: 1, TypeID: fan.ID, Capability: fan.Version, Fields: []string{"action.switch"}},
	}
	h.layout = h.layoutForFloor(t, roles)
	for i := range h.rooms {
		r := &h.rooms[i]
		add := func(def api.NodeType, name string) api.Node {
			return h.newDevice(t, def, fmt.Sprintf("%s-%02d", name, i+1))
		}
		r.sensor = add(probe, "probe")
		a, b, c := add(h.light, "light"), add(h.light, "side-a"), add(h.light, "side-b")
		f := add(fan, "fan")
		r.instance = h.room(t, h.layout, fmt.Sprintf("room-%02d", i+1), h.link(t, r.sensor, roles[0]), h.link(t, a, roles[1]), h.link(t, b, roles[2]), h.link(t, c, roles[2]), h.link(t, f, roles[3]))
		r.probe = h.enroll(t, h.send, r.sensor)
		r.front, r.side = h.enroll(t, h.send, a), h.enroll(t, h.send, b)
		// Leave the last side lamp in room-01 without a live session.
		if i != 0 {
			h.enroll(t, h.send, c)
		}
		r.fan = h.enroll(t, h.send, f)
		if _, err := h.journal.Configure(h.ctx, api.Window{NodeID: r.sensor.ID, NodeRevision: r.sensor.Revision, Key: "temperature", Above: 30, Below: 28, Seconds: 60, Enabled: true}); err != nil {
			t.Fatal("window", i+1, err)
		}
		h.publishRoom(t, r, 1)
		if r.hot.GraphID != h.graph.ID || r.cool.GraphVersion != h.graph.Version || r.meeting.GraphID != h.graph.ID {
			t.Fatal("shared graph")
		}
	}
	h.worker.Cycle(t.Context())
	t.Logf("rooms=10 roles=4 devices=50 online=49 graph=%s/v%d template=%s/v%d", h.graph.ID, h.graph.Version, h.layout.ID, h.layout.Version)
	return h
}

func (h *floorLab) newDevice(t *testing.T, def api.NodeType, name string) api.Node {
	t.Helper()
	v, err := nodeService(h.roleLab).Save(h.ctx, api.SaveNode{Change: api.NodeChange{Action: "create", Name: name, TypeID: def.ID, Version: def.Version, Endpoints: []api.NodeEndpoint{}}})
	if err != nil {
		t.Fatal("device", name, err)
	}
	return v
}
func (h *floorLab) layoutForFloor(t *testing.T, roles []api.SceneRole) api.SceneTemplate {
	return h.roomLab.layout(t, roles, h.light.Schema.Actions[0].Inputs, nil)
}

type roomClient struct {
	user          api.Member
	app           api.ClientApp
	grant         api.ClientGrant
	cookie, token string
}

func (h *floorLab) delegate(t *testing.T, r *classroom, label string, tablet bool) roomClient {
	t.Helper()
	user, _ := h.account(t, label+"-user")
	h.bind(t, user, h.create(t, label+"-project", "projects.read"), projects.Scope(r.instance.ProjectID))
	rights := []string{"scenes.read", "scenes.run", "scenes.observe"}
	if tablet {
		rights = append(rights, "scenes.subscribe")
	}
	h.bind(t, user, h.create(t, label+"-room", rights...), scenes.Scope(r.instance))
	reg := publicRegistration()
	reg.Name = label
	reg.RedirectURI = "com.example." + label + ":/callback"
	a := h.edit(t, registerClient(reg)).Application
	a = h.edit(t, appChange(a, "enable")).Application
	return h.authorizeRoom(t, roomClient{user: user, app: a, cookie: h.loginUser(t, user)}, r, tablet)
}

func (h *floorLab) authorizeRoom(t *testing.T, c roomClient, r *classroom, tablet bool) roomClient {
	t.Helper()
	g := h.scope(c.user, r.dim)
	g.RatePerMinute, g.TimeoutSeconds = 20, 10
	g.Operations[0].Inputs = append([]api.FieldSpec(nil), g.Operations[0].Inputs...)
	max := float64(40)
	g.Properties = []api.ClientField{{Role: "front", Field: "property.brightness"}}
	if tablet {
		max = 70
		g.Operations = append(g.Operations, api.ClientOperation{Key: "meeting", Version: r.meeting.Ref.Version})
		g.Properties = append(g.Properties, api.ClientField{Role: "probe", Field: "property.temperature"})
		g.Events = []api.ClientField{{Role: "probe", Field: "property.temperature"}}
	}
	g.Operations[0].Inputs[0].Maximum = &max
	c.grant = *h.edit(t, clientGrant(c.app, g)).Grant
	c.token = h.exchange(t, c.cookie, c.app, c.grant)
	t.Logf("room=%s app=%s subject=%s grant=%s issuer=%s binding=%d", r.instance.Name, c.app.ID, c.user.ID, c.grant.ID, c.grant.Issuer, c.grant.Scope.BindingRevision)
	return c
}
