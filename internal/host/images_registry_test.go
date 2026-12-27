package host

import (
	"crypto/rand"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestContainerRegistrySettings(t *testing.T) {
	h := newStagedContainerLab(t, "test", "production")
	s := h.service
	if _, err := s.RegistryConfig(h.actor, h.source); !errors.Is(err, access.ErrDenied) {
		t.Fatal("image access must not grant host management", err)
	}
	h.bind(t, h.user, h.create(t, "dockeradmin", "containers.read", "containers.bind"), domain.Whole)
	if _, err := s.RegistryConfig(h.actor, h.destination); !errors.Is(err, access.ErrDenied) {
		t.Fatal("production", err)
	}
	config := func() api.RegistryConfig {
		t.Helper()
		v, err := s.RegistryConfig(h.actor, h.source)
		if err != nil {
			t.Fatal("config", err)
		}
		return v
	}
	save := func(v api.RegistryConfig) api.RegistryConfig {
		t.Helper()
		ticket, err := s.RegistryReview(h.actor, v)
		if err != nil {
			t.Fatal("review", err)
		}
		apply := api.RegistryApply{Config: v, Token: ticket.Token}
		if out, err := s.RegistryApply(h.actor, apply); err != nil || !out.OK {
			t.Fatal("apply", err)
		}
		if _, err := s.RegistryApply(h.actor, apply); !errors.Is(err, access.ErrConflict) {
			t.Fatal("stale review", err)
		}
		got := config()
		v.PolicyRevision++
		if got != v {
			t.Fatal("configuration changed", got, v)
		}
		return got
	}
	v := config()
	v.Repository = "team/app"
	for _, host := range []string{"bad@host.local", "localhost", "127.0.0.1:8000", "169.254.169.254", "192.168.17.1", "registry.example:0", "registry.example:99999", "registry.example/path"} {
		v.Host = host
		if _, err := s.RegistryReview(h.actor, v); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("address", host, err)
		}
	}
	v.Host, v.PrivateIP = "registry.example", "192.168.17.1"
	if _, err := s.RegistryReview(h.actor, v); !errors.Is(err, access.ErrDenied) {
		t.Fatal("private network", err)
	}
	v.PrivateIP = ""
	v = save(v)
	page, err := s.List(h.actor, api.ContainerQuery{ProjectID: v.Target.ProjectID})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, target := range page.Targets {
		if target.TargetID == v.Target.TargetID {
			found = target.Registry == "registry.example/team/app" && target.RegistryVersion == 0 && target.PolicyRevision == v.PolicyRevision
		} else if target.Registry != "" {
			t.Fatal("other host inherited registry")
		}
	}
	if !found {
		t.Fatal("registry not shown")
	}
	v.Username = "owner"
	dst, err := s.RegistryTarget(h.actor, v)
	if err != nil || dst.Target == "" {
		t.Fatal("target", err)
	}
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
	c := change(api.VaultChange{Action: "create", Name: "registry", Purpose: "delivery"}, rand.Text())
	c = change(api.VaultChange{Action: "attach", ID: c.ID, Revision: c.Revision, Kind: "connection", Target: dst.Target, MemberID: h.user.ID}, "")
	v.Credential, v.Version = c.ID, c.Version
	v = save(v)
	for _, mutate := range []func(*api.RegistryConfig){
		func(x *api.RegistryConfig) { x.Host = "another.example" },
		func(x *api.RegistryConfig) { x.Repository = "another/app" },
		func(x *api.RegistryConfig) { x.Username = "another" },
	} {
		changed := v
		mutate(&changed)
		if _, err := s.RegistryReview(h.actor, changed); !errors.Is(err, access.ErrDenied) {
			t.Fatal("credential rebound", err)
		}
	}
	change(api.VaultChange{Action: "rotate", ID: c.ID, Revision: c.Revision}, rand.Text())
	if _, err := s.RegistryTags(h.actor, api.RegistryTagQuery{Target: v.Target, PolicyRevision: v.PolicyRevision}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("old registry grant", err)
	}
	save(api.RegistryConfig{Target: v.Target, PolicyRevision: v.PolicyRevision})
}

func TestContainerProjectRegistryWithoutMachine(t *testing.T) {
	h := newStagedContainerLab(t, "test", "production")
	s := h.service
	ref := api.ContainerTarget{ProjectID: h.source.ProjectID}
	// No SSH, delivery target privilege, granted connections or Docker required.
	_, owner, _ := h.operator(t, "project_images", "projects.read", "delivery.read", "delivery.artifacts", "containers.read", "containers.image", "containers.bind")
	delivery := s.Delivery
	s.Delivery = nil
	if _, err := s.RegistryConfig(owner, api.ContainerTarget{ProjectID: ref.ProjectID, Revision: 1}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("ambiguous project target", err)
	}
	if _, err := s.RegistryConfig(h.reviewer, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("reviewer read the registry", err)
	}
	v, err := s.RegistryConfig(owner, ref)
	if err != nil || v.Target != ref || v.Host != "" || v.ReadOnly {
		t.Fatal("first configuration", v, err)
	}
	v.Host, v.Repository = "registry.example", "team/app"
	save := func(v api.RegistryConfig) {
		t.Helper()
		ctx := owner
		if v.Target.TargetID != "" {
			ctx = h.actor
		}
		ticket, err := s.RegistryReview(ctx, v)
		if err != nil {
			t.Fatal("registry review", err)
		}
		if _, err := s.RegistryApply(ctx, api.RegistryApply{Config: v, Token: ticket.Token}); err != nil {
			t.Fatal("registry save", err)
		}
	}
	save(v)
	if _, err := s.RegistryTags(owner, api.RegistryTagQuery{Target: ref, PolicyRevision: 0}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale tag listing must not connect", err)
	}
	if _, err := s.Resolve(owner, api.RegistryQuery{Target: ref, Tag: "latest", PolicyRevision: 0}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale resolution must not connect", err)
	}
	view, err := s.RegistryConfig(h.actor, ref)
	if err != nil || !view.ReadOnly || view.Host != v.Host || view.PolicyRevision != 1 {
		t.Fatal("read-only registry view", view, err)
	}
	s.Delivery = delivery
	h.bind(t, h.user, h.create(t, "dockeradmin", "containers.read", "containers.bind"), domain.Whole)
	host := func() api.RegistryConfig {
		t.Helper()
		hc, err := s.RegistryConfig(h.actor, h.source)
		if err != nil {
			t.Fatal(err)
		}
		return hc
	}
	inherited := host()
	if !inherited.Inherited || inherited.Host != v.Host {
		t.Fatal("missing project default", inherited)
	}
	page, err := s.List(h.actor, api.ContainerQuery{ProjectID: ref.ProjectID})
	if err != nil || len(page.Targets) != 2 {
		t.Fatal("targets", err)
	}
	for _, target := range page.Targets {
		if target.Stage == "production" && target.Registry != "" || target.Stage == "test" && target.Registry != "registry.example/team/app" {
			t.Fatal("unexpected host registry", target)
		}
	}
	override := inherited
	override.Host = "private.example"
	save(override)
	explicit := host()
	if explicit.Inherited || explicit.Host != override.Host || explicit.PolicyRevision == inherited.PolicyRevision {
		t.Fatal("host override", explicit)
	}
	v.PolicyRevision = 1
	v.Repository = "other/app"
	save(v)
	if host() != explicit {
		t.Fatal("default overwrote host")
	}
	save(api.RegistryConfig{Target: h.source, PolicyRevision: explicit.PolicyRevision})
	after := host()
	if !after.Inherited || after.Repository != v.Repository || after.PolicyRevision == inherited.PolicyRevision {
		t.Fatal("default not restored", after)
	}
	save(api.RegistryConfig{Target: ref, PolicyRevision: 2})
	if host().Host != "" {
		t.Fatal("cleared default still visible")
	}
}
