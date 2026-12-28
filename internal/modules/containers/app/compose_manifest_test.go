package app

import (
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

func TestComposePinsExactInputs(t *testing.T) {
	m := api.ComposeManifest{ProjectID: "project", Name: "abc", Services: []api.ComposeService{
		{Name: "data", Volumes: []string{"data:/data:rw"}},
		{Name: "web", Depends: []api.ComposeDependency{{Name: "data", Healthy: true}}, Environment: []api.ComposeVariable{{Name: "URL", Variable: "SERVICE_URL"}}},
	}}
	if !validManifest(m) {
		t.Fatal("valid manifest refused")
	}
	args := map[string]string{"image1": domain.Sum([]byte("db")), "image2": domain.Sum([]byte("web"))}
	env := map[string]string{"SERVICE_URL": "test.local", "IGNORE": "private"}
	resolve := func() (engine.ComposePlan, error) {
		return resolveCompose(m, args, env, strings.Repeat("A", 26), "1001", nil)
	}
	check := func() {
		t.Helper()
		if _, err := resolve(); err == nil {
			t.Fatal("accepted invalid definition or source")
		}
	}
	plan, err := resolve()
	if err != nil || len(plan.Services[0].Environment) != 0 || len(plan.Services[1].Environment) != 1 || plan.Services[1].Environment[0] != "URL=test.local" {
		t.Fatal("unexpected variable resolution", err)
	}
	delete(env, "SERVICE_URL")
	check()
	env["SERVICE_URL"] = "value\nBAD=1"
	check()
	env["SERVICE_URL"] = "different"
	changed, err := resolve()
	if err != nil || changed.Digest() == plan.Digest() {
		t.Fatal("did not detect changed variable", err)
	}
	args["image3"] = args["image1"]
	check()
	delete(args, "image3")
	args["image2"] = "app:latest"
	check()
	args["image2"] = plan.Services[1].Image
	m.Services[0].Depends = []api.ComposeDependency{{Name: "web"}}
	check()
	m.Services[0].Depends = nil
	m.Services[0].Volumes = []string{"/host:/data:rw"}
	check()
	m.Services[0].Volumes = nil
	m.Services[1].Environment = append(m.Services[1].Environment, m.Services[1].Environment[0])
	check()
}

func TestComposeReceiptsAreNotInterchangeable(t *testing.T) {
	plan := engine.ComposePlan{Project: "project", Stack: "store", Operation: strings.Repeat("A", 26), Services: []engine.ComposeService{{Name: "web", Image: domain.Sum([]byte("image"))}}}
	svc := engine.ComposeInstance{Operation: plan.Operation, Service: "web", Image: plan.Services[0].Image, Name: "store-web-1", ID: strings.Repeat("a", 64), Health: "running", Configuration: domain.Sum([]byte("generation"))}
	r := engine.ComposeReceipt{Configuration: plan.Digest(), Instances: []engine.ComposeInstance{svc}}
	if !stackReceipt(plan, r) {
		t.Fatal("valid receipt refused")
	}
	r.Configuration = domain.Sum([]byte("another-stack"))
	if stackReceipt(plan, r) {
		t.Fatal("accepted another selection")
	}
	r.Configuration = plan.Digest()
	r.Instances[0].ID = ""
	if stackReceipt(plan, r) {
		t.Fatal("missing container")
	}
	r.Instances[0] = svc
	r.Instances[0].Operation = strings.Repeat("B", 26)
	if stackReceipt(plan, r) {
		t.Fatal("different release")
	}
	r.Instances[0] = svc
	r.Instances[0].Health = "starting"
	if stackReceipt(plan, r) {
		t.Fatal("not yet running")
	}
}
