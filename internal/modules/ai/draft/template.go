package draft

import "github.com/Yui100901/matrestra/api"

type canvas struct {
	api.GraphDraft
	cursor string
	x      int
}

func (c *canvas) parameter(name, kind, label string) {
	c.Nodes[0].Parameters = append(c.Nodes[0].Parameters, api.GraphPort{Name: name, Kind: kind, Label: label, Required: true})
}

func (c *canvas) node(id, kind string, y int, inputs ...api.GraphInput) {
	n := api.GraphNode{ID: id, Type: kind, Version: 1, X: c.x, Y: y, Sources: []string{}, Inputs: inputs}
	if kind == "engine.start" {
		n.Sources = []string{"MANUAL"}
	}
	c.Nodes = append(c.Nodes, n)
	if c.cursor != "" {
		c.Edges = append(c.Edges, api.GraphEdge{From: c.cursor, To: id})
	}
	c.cursor = id
	c.x += 225
}

func ref(name, from, port string) api.GraphInput {
	return api.GraphInput{Name: name, From: from, Port: port}
}

func (c *canvas) pair(steps []string, parallel bool, add func(string, int)) {
	if len(steps) != 2 || !parallel {
		for _, name := range steps {
			add(name, 150)
		}
		return
	}
	c.node("split", "engine.parallel", 150)
	x := c.x
	add(steps[0], 40)
	left := c.cursor
	c.x, c.cursor = x, "split"
	add(steps[1], 260)
	c.node("join", "engine.join", 150)
	c.Edges = append(c.Edges, api.GraphEdge{From: left, To: "join"})
}

// The template contains only typed input slots, never executable strings,
// provider IDs, keys, literal hosts, publications or trigger definitions.
func Template(v Intent) api.GraphDraft {
	var c canvas
	c.node("start", "engine.start", 150)
	parallel := v.Rules["parallel"] == Must
	if v.Rules["build"] == Must {
		c.parameter("profile", "text", "测试构建配置标识@版本")
		c.node("build", "delivery.shell", 150, ref("profile", "start", "profile"))
	}
	if v.Rules["wait"] == Must {
		waits := []string{"seconds"}
		if parallel && v.Rules["deploy"] != Must {
			waits = []string{"seconds_a", "seconds_b"}
		}
		c.pair(waits, parallel, func(name string, y int) {
			c.parameter(name, "number", "等待秒数")
			c.node("wait_"+name, "engine.wait", y, ref("seconds", "start", name))
		})
	}
	if v.Rules["deploy"] == Must {
		var artifacts []string
		for _, key := range []string{"primary", "secondary"} {
			if v.Rules[key] == Must {
				artifacts = append(artifacts, key)
			}
		}
		c.pair(artifacts, parallel, func(key string, y int) {
			port, label := "artifact", "主产物"
			if key == "secondary" {
				port, label = "secondary", "次产物"
			}
			target := "target_" + key
			c.parameter(target, "text", label+"测试目标标识@修订")
			producer := "build"
			if v.Rules["build"] != Must {
				producer = "start"
				c.parameter(port, "artifact", label)
			}
			c.node("deploy_"+key, "delivery.deploy", y, ref("target", "start", target), ref("artifact", producer, port))
		})
	}
	c.node("end", "engine.end", 150)
	return c.GraphDraft
}
