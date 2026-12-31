package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/acceptance"
	control "github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/search"
)

// With explicit lab opt-in, exercise the seven installed handlers in one
// published graph. Only provisioning of the SSH identity and file original
// is synthetic. Network traffic uses the restricted socket and TLS registry.
func TestContainerGraphOnEngine(t *testing.T) {
	f := acceptance.Graph(t)
	h := newContainerLab(t, "test")
	h.executable(t, f.Probe)
	defineImageProduct(t, h)
	_, owner, _ := h.operator(t, "registryadmin", "vault.manage")
	change := func(v api.VaultChange, value string) api.Credential {
		t.Helper()
		ticket, err := h.secrets.Review(owner, api.VaultReview{Change: v, Proof: operatorProof(), Value: value})
		if err != nil {
			t.Fatal(v.Action, err)
		}
		c, err := h.secrets.Apply(owner, api.VaultApply{Change: v, Token: ticket.Token, Value: value})
		if err != nil {
			t.Fatal(v.Action, err)
		}
		return c
	}
	c := change(api.VaultChange{Action: "create", Name: "registry", Purpose: "delivery"}, f.Password)
	c = change(api.VaultChange{Action: "attach", ID: c.ID, Revision: c.Revision, Kind: "connection", Target: "registry.lab", MemberID: h.user.ID}, "")
	p := h.service.Policies[0]
	p.Engine, p.Socket = f.Engine, f.Socket
	p.Registry = &control.Registry{ID: "lab", Host: f.Server.Host, Repository: f.Server.Repository, Username: f.Server.Username, CAFile: f.CAFile, Credential: c.ID, Version: c.Version}
	raw, err := json.Marshal([]control.Policy{p})
	if err != nil {
		t.Fatal(err)
	}
	list, err := control.Policies(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	connect := func(ctx context.Context, a access.Subject, machine remote.Target, guard control.Guard, use func(*ssh.Client) error) error {
		if a.Space != h.space || machine.Binding.Trusted.Fingerprint != p.Fingerprint || h.db.Write(ctx, guard) != nil {
			return access.ErrDenied
		}
		return use(f.Client)
	}
	live, err := control.New(h.roleLab.runtime(), h.keyFor(t, control.KeyPurpose), list, connect)
	if err != nil {
		t.Fatal(err)
	}
	h.service.Policies, h.service.Connect = live.Policies, live.Connect
	from := func(name, step string) api.GraphInput { return api.GraphInput{Name: name, From: step, Port: name} }
	run := h.runContainers(t,
		containerNode(h.source, "build", literalInput("artifact", h.file.ID)),
		containerNode(h.source, "export", from("image", "build")),
		containerNode(h.source, "import", from("package", "export")),
		containerNode(h.source, "push", from("image", "build"), literalInput("tag", "candidate")),
		containerNode(h.source, "record", literalInput("product", "app@1"), from("image", "build"), from("manifest", "push")),
		containerNode(h.source, "pull", from("manifest", "push")),
		containerNode(h.source, "deploy", from("image", "pull"), literalInput("name", f.Name)))
	page, err := h.service.List(h.actor, api.ContainerQuery{ProjectID: h.source.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	results := map[string]api.ContainerOperation{}
	for _, o := range page.Items {
		if domain.Digest(o.Image) && !slices.Contains(f.Images, o.Image) {
			f.Images = append(f.Images, o.Image)
		}
		if o.State != "success" || o.RunID != run.Run.ID {
			t.Errorf("unexpected %s result %s", o.Kind, o.State)
		}
		results[o.Kind] = o
	}
	if run.Run.Status != "success" || len(results) != 7 {
		t.Fatal("graph", run.Run.Status, len(results))
	}
	if !domain.Digest(results["build"].Image) || results["deploy"].Health != "healthy" ||
		results["deploy"].Image != results["pull"].Image || results["push"].Manifest != results["pull"].Manifest ||
		!domain.Digest(results["import"].Image) || results["export"].PackageID != results["import"].PackageID {
		t.Fatal("image or package binding")
	}
	versions, err := h.service.ImageProductVersions(h.actor, api.ImageProductQuery{ProjectID: h.source.ProjectID, Name: "app"})
	if err != nil || len(versions.Items) != 1 || versions.Items[0].Manifest != results["push"].Manifest || versions.Items[0].Registration.BuiltBy != results["build"].ID || versions.Items[0].Registration.PushedBy != results["push"].ID {
		t.Fatal("unverified image product copy", err)
	}
	query := api.RegistryQuery{Target: h.source, Tag: "candidate"}
	tags, err := h.service.RegistryTags(h.actor, api.RegistryTagQuery{Target: h.source, PolicyRevision: p.Revision})
	if err != nil || !slices.Contains(tags.Tags, query.Tag) {
		t.Fatal("missing published registry tag", err)
	}
	index := &search.Registry{Runtime: h.roleLab.runtime()}
	index.RegisterNames("projects", h.projectLab.service.ProjectNames)
	index.Register("containers", h.service.FindImages, "image")
	tagSearch := api.ResourceQuery{Keyword: query.Tag, Kind: "image"}
	hits := lookup(t, index, h.actor, tagSearch, 1)
	if hit := hits.Items[0]; hit.ID != query.Tag || hit.TargetID != h.source.TargetID || hit.Status != "registry" {
		t.Fatal("wrong registry link", hit)
	}
	lookup(t, index, h.reviewer, tagSearch, 0)
	pin, err := h.service.Resolve(h.actor, query)
	if err != nil || pin.Digest != results["push"].Manifest || pin.Platform != p.Platform {
		t.Fatal("registry pin", err)
	}
	digestSearch := api.ResourceQuery{Keyword: pin.Digest, Kind: "image"}
	lookup(t, index, h.actor, digestSearch, 1)
	report, err := json.Marshal([]any{page, run, pin, hits})
	if err != nil || bytes.Contains(report, []byte(f.Password)) || bytes.Contains(report, []byte(base64.StdEncoding.EncodeToString([]byte(f.Server.Username+":"+f.Password)))) {
		t.Fatal("unexpected credential disclosure")
	}
	change(api.VaultChange{Action: "rotate", ID: c.ID, Revision: c.Revision}, rand.Text())
	lookup(t, index, h.actor, tagSearch, 0)
	lookup(t, index, h.actor, digestSearch, 0)
	if _, err := h.service.Resolve(h.actor, query); !errors.Is(err, access.ErrDenied) {
		t.Fatal("rotated credential still in use")
	}
	t.Log("seven graph steps, vault, private TLS registry, healthy deployment and rotation verified")
}
