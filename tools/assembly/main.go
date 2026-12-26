// Command assembly generates the Go, migration and web entry selections together.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/internal/platform/module"
)

type preset struct {
	Name, Tag string
	Extras    []string
	Mounts    []string
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	presets := []preset{
		{"core", "", nil, nil},
		{"notes", "lab_notes", []string{"notes"}, nil},
		{"full", "lab_full", []string{"notes", "reports"}, nil},
		{"directory", "directory", []string{"catalog"}, []string{"mountCatalog"}},
		{"inventory", "inventory", []string{"catalog", "nodes"}, []string{"mountCatalog", "mountNodes"}},
		{"license", "license", []string{"catalog", "nodes", "identity", "https", "products", "licenses"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountProducts", "mountLicenses"}},
		{"engine", "engine", []string{"engine"}, []string{"mountEngine"}},
		{"projects", "projects", []string{"catalog", "projects"}, []string{"mountCatalog", "mountProjects"}},
		{"ssh", "ssh", []string{"catalog", "nodes", "vault", "ssh"}, []string{"mountCatalog", "mountNodes", "mountVault", "mountSSH"}},
		{"services", "services", []string{"catalog", "services"}, []string{"mountCatalog", "mountServices"}},
		{"logs", "logs", []string{"catalog", "services", "logs"}, []string{"mountCatalog", "mountServices", "mountLogs"}},
		{"ops", "ops", []string{"catalog", "nodes", "vault", "ssh", "services", "logs", "ops"}, []string{"mountCatalog", "mountNodes", "mountVault", "mountSSH", "mountServices", "mountLogs", "mountOps"}},
		{"delivery", "delivery", []string{"catalog", "nodes", "vault", "ssh", "projects", "engine", "delivery"}, []string{"mountCatalog", "mountNodes", "mountVault", "mountSSH", "mountProjects", "mountEngine", "mountDelivery"}},
		{"containers", "containers", []string{"catalog", "nodes", "vault", "ssh", "projects", "engine", "delivery", "containers"}, []string{"mountCatalog", "mountNodes", "mountVault", "mountSSH", "mountProjects", "mountEngine", "mountDelivery", "mountContainers"}},
		{"notifications", "notifications", []string{"vault", "notifications"}, []string{"mountVault", "mountNotifications"}},
		{"ai", "ai", []string{"vault", "engine", "ai"}, []string{"mountVault", "mountEngine", "mountAI"}},
		{"sensors", "sensors", []string{"catalog", "nodes", "identity", "https", "telemetry", "events", "notices", "actions"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountTelemetry", "mountEvents", "mountNotices", "mountActions"}},
		{"iot", "iot", []string{"catalog", "nodes", "identity", "https", "wss", "mqtt", "telemetry", "events", "notices", "actions", "batches", "projects", "scenes", "clients"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountTelemetry", "mountEvents", "mountNotices", "mountActions", "mountBatches", "mountProjects", "mountScenes", "mountClients"}},
		{"rooms", "rooms", []string{"catalog", "nodes", "identity", "https", "wss", "mqtt", "telemetry", "events", "notices", "actions", "batches", "projects", "engine", "scenes", "clients"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountTelemetry", "mountEvents", "mountNotices", "mountActions", "mountBatches", "mountProjects", "mountEngine", "mountScenes", "mountClients"}},
		{"flows", "flows", []string{"catalog", "projects", "engine", "scenes", "clients"}, []string{"mountCatalog", "mountProjects", "mountEngine", "mountScenes", "mountClients"}},
		{"wss", "wss", []string{"catalog", "nodes", "identity", "wss", "telemetry", "events", "notices", "actions"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountTelemetry", "mountEvents", "mountNotices", "mountActions"}},
		{"mqtt", "mqtt", []string{"catalog", "nodes", "identity", "mqtt", "telemetry", "events", "notices", "actions"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountTelemetry", "mountEvents", "mountNotices", "mountActions"}},
		{"complete", "complete", []string{"catalog", "nodes", "identity", "https", "wss", "mqtt", "telemetry", "events", "notices", "actions", "batches", "products", "licenses", "vault", "engine", "projects", "scenes", "clients", "ssh", "services", "logs", "ops", "delivery", "containers", "ai", "notifications"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountTelemetry", "mountEvents", "mountNotices", "mountActions", "mountBatches", "mountProducts", "mountLicenses", "mountVault", "mountEngine", "mountProjects", "mountScenes", "mountClients", "mountSSH", "mountServices", "mountLogs", "mountOps", "mountDelivery", "mountContainers", "mountAI", "mountNotifications"}},
		{"resources", "resources", []string{"catalog", "nodes", "identity", "https", "vault"}, []string{"mountCatalog", "mountNodes", "mountDevices", "mountVault"}},
	}
	for _, p := range presets {
		// A package is selected by one tag. Incompatible tag combinations fail
		// to compile instead of silently widening a deployment.
		var constraints []string
		for _, other := range presets {
			if other.Tag == "" {
				continue
			}
			term := other.Tag
			if p.Tag != term {
				term = "!" + term
			}
			constraints = append(constraints, term)
		}
		p.Tag = strings.Join(constraints, " && ")
		generate(p)
	}
}

func generate(p preset) {
	var code bytes.Buffer
	fmt.Fprintf(&code, "// Code generated by go generate ./internal/host. DO NOT EDIT.\n//go:build %s\n\npackage host\nimport (\n", p.Tag)
	const base = "github.com/Yui100901/matrestra/internal/"
	fmt.Fprintf(&code, "%q\n%q\n%q\n", base+"platform", base+"platform/module", base+"modules/iam")
	var defs []module.Definition
	type item struct {
		ID         string          `json:"id"`
		Migrations []string        `json:"migrations"`
		Page       json.RawMessage `json:"page,omitempty"`
	}
	var items []item
	for _, id := range append([]string{"platform", "iam"}, p.Extras...) {
		dir := "../modules/" + id
		if id == "platform" {
			dir = "../platform"
		}
		raw, err := os.ReadFile(dir + "/manifest.json")
		must(err)
		def, err := module.Parse(raw)
		must(err)
		if def.ID != id {
			panic("module ID mismatch")
		}
		defs = append(defs, def)
		paths, err := filepath.Glob(dir + "/migrations/*.sql")
		must(err)
		entry := item{ID: id, Migrations: []string{}}
		for _, file := range paths {
			entry.Migrations = append(entry.Migrations, filepath.Base(file))
		}
		if id != "platform" && id != "iam" {
			fmt.Fprintf(&code, "%q\n", base+"modules/"+id)
			entry.Page, err = os.ReadFile(dir + "/page.json")
			must(err)
		}
		items = append(items, entry)
	}
	order, err := module.Resolve(defs)
	must(err)
	// Keep the migration index in the same topological order as the CLI.
	index := make(map[string]int, len(order))
	for i, def := range order {
		index[def.ID] = i
	}
	slices.SortFunc(items, func(a, b item) int { return index[a.ID] - index[b.ID] })
	raw, err := json.MarshalIndent(items, "", "  ")
	must(err)
	must(os.MkdirAll("../../web/assemblies", 0755))
	must(os.WriteFile("../../web/assemblies/"+p.Name+".json", append(raw, '\n'), 0644))
	fmt.Fprint(&code, ")\nfunc installed()[]module.Bundle{return []module.Bundle{platform.Bundle,iam.Bundle,")
	for _, id := range p.Extras {
		fmt.Fprintf(&code, "%s.Bundle,", id)
	}
	fmt.Fprintln(&code, "}}")
	fmt.Fprintf(&code, "var featureMounts=[]featureMount{%s}\n", strings.Join(p.Mounts, ","))
	gateway := "nil"
	var bind []string
	for _, name := range []string{"https", "wss"} {
		if slices.Contains(p.Extras, name) {
			bind = append(bind, "bind"+strings.ToUpper(name))
		}
	}
	if len(bind) > 0 {
		gateway = "openDeviceTLS(" + strings.Join(bind, ",") + ")"
	}
	fmt.Fprintf(&code, "var deviceGateway featureGateway = %s\n", gateway)
	broker := "nil"
	if slices.Contains(p.Extras, "mqtt") {
		broker = "openBroker"
	}
	fmt.Fprintf(&code, "var brokerGateway featureBroker = %s\n", broker)
	src, err := format.Source(code.Bytes())
	must(err)
	must(os.WriteFile("assembly_"+p.Name+"_gen.go", src, 0644))
}
