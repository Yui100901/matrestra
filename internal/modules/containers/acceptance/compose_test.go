package acceptance

import (
	"crypto/rand"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
)

// The existing explicit disposable Linux lab is the only place allowed to
// run this test. All deployment calls use its restricted SSH Engine client.
func TestCompose(t *testing.T) {
	c := connect(t)
	ctx := t.Context()
	payload := executable(t, "service")
	store := build(t, c, payload, domain.Sum(payload))
	payload = executable(t, "probe")
	api := build(t, c, payload, domain.Sum(payload))
	volume := name()
	plan := engine.ComposePlan{
		Project: rand.Text(), Stack: strings.ToLower(rand.Text()), Operation: rand.Text(),
		Services: []engine.ComposeService{
			{Name: "store", Image: store, ReadOnly: true, Volumes: []string{volume + ":/data:rw"}, Environment: []string{"FIXTURE=42"}},
			{Name: "api", Image: api, ReadOnly: true, Depends: map[string]string{"store": "service_healthy"}},
		},
	}
	project := "label=io.matrestra.compose.project=" + plan.Project
	stack := "label=com.docker.compose.project=" + plan.Stack
	t.Cleanup(func() {
		for _, id := range strings.Fields(docker(t, "ps", "--all", "--no-trunc", "--quiet", "--filter", project, "--filter", stack)) {
			docker(t, "rm", "--force", id)
		}
		for _, id := range strings.Fields(docker(t, "network", "ls", "--no-trunc", "--quiet", "--filter", project, "--filter", stack)) {
			docker(t, "network", "rm", id)
		}
		for _, v := range strings.Fields(docker(t, "volume", "ls", "--quiet", "--filter", project, "--filter", stack)) {
			if v == volume {
				docker(t, "volume", "rm", v)
			}
		}
	})
	first, err := c.Compose(ctx, plan, false)
	if err != nil || len(first.Instances) != 2 || first.Instances[1].Health != "healthy" {
		t.Fatal("first deployment", err)
	}
	if verified, err := connect(t).Compose(ctx, plan, true); err != nil || !reflect.DeepEqual(first, verified) {
		t.Fatal("read-only lookup", err)
	}
	networkID := docker(t, "network", "inspect", "--format", "{{.Id}}", plan.NetworkName())
	created := docker(t, "volume", "inspect", "--format", "{{.CreatedAt}}", volume)
	if networkID == "" || created == "" {
		t.Fatal("missing stack resources")
	}

	// The first dependency fails its built-in health command. The preceding
	// healthy stack must be restored, with newly verified process generations.
	plan.Previous = first.Instances
	plan.Operation = rand.Text()
	plan.Services[0].Environment = []string{"FIXTURE=41"}
	old, err := c.Compose(ctx, plan, false)
	if !errors.Is(err, engine.ErrRestored) || len(old.Instances) != 2 {
		t.Fatal("rollback", err)
	}
	for i, v := range old.Instances {
		if v.ID != first.Instances[i].ID || v.Health != "healthy" {
			t.Fatal("previous service not recovered")
		}
	}
	plan.Previous = old.Instances
	plan.Operation = rand.Text()
	plan.Services[0].Environment = []string{"FIXTURE=42", "RELEASE=two"}
	next, err := c.Compose(ctx, plan, false)
	if err != nil || len(next.Instances) != 2 || next.Configuration != plan.Digest() {
		t.Fatal("upgrade", err)
	}
	if after, err := connect(t).Compose(ctx, plan, true); err != nil || !reflect.DeepEqual(next, after) {
		t.Fatal("upgraded lookup", err)
	}
	if docker(t, "volume", "inspect", "--format", "{{.CreatedAt}}", volume) != created ||
		docker(t, "network", "inspect", "--format", "{{.Id}}", plan.NetworkName()) != networkID {
		t.Fatal("resources not retained")
	}
	if rows := strings.Fields(docker(t, "ps", "--all", "--no-trunc", "--quiet", "--filter", project, "--filter", stack)); len(rows) != 2 {
		t.Fatal("unexpected old replica")
	}
}
