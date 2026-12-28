package host

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (h *deliveryLab) credentialLocations(t *testing.T, actor context.Context, c api.Credential, kinds ...string) api.VaultUsage {
	t.Helper()
	out, err := h.secrets.Usage(actor, api.VaultUsageQuery{ID: c.ID, Revision: c.Revision})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, row := range out.Current {
		if row.CanVerify || row.Version != 1 || row.Revision < 1 || row.ID != h.set.ProjectID {
			t.Fatal("wrong binding", row)
		}
		got = append(got, row.Kind)
	}
	slices.Sort(got)
	slices.Sort(kinds)
	if !slices.Equal(got, kinds) || len(out.History) > 0 {
		t.Fatal("current kinds", got, "expected", kinds)
	}
	return out
}

func hiddenUsage(t *testing.T, out api.VaultUsage, fields ...string) {
	t.Helper()
	raw, _ := json.Marshal(out)
	for _, value := range fields {
		if value != "" && strings.Contains(string(raw), value) {
			t.Fatal("private binding details disclosed")
		}
	}
}

func TestVaultConsumerHooks(t *testing.T) {
	h := hooksFixture(t)
	h.secrets.Consumers = map[string]credentialSource{"delivery": h.svc.CredentialConsumers}
	list, err := h.secrets.List(h.actor)
	if err != nil || len(list) != 1 {
		t.Fatal(err)
	}
	c := list[0]
	view := h.credentialLocations(t, h.actor, c, "hook")
	hiddenUsage(t, view, h.secret, h.push.ID, h.push.Rule.ID, h.user.ID)
	if view.Current[0].Alias != h.push.Alias || view.Current[0].State != "enabled" {
		t.Fatal("wrong webhook")
	}
	_, limited, _ := h.operator(t, "hookviewer", "projects.read", "delivery.read", "vault.manage")
	h.credentialLocations(t, limited, c)
	h.push.Enabled = false
	h.bindHook(t, h.push)
	if h.credentialLocations(t, h.actor, c, "hook").Current[0].State != "disabled" {
		t.Fatal("disabled trigger appeared enabled")
	}
}

func TestVaultConsumerDeliveryBindings(t *testing.T) {
	h := newTransfers(t, "test", "delivery.protect", "delivery.configure", "delivery.build", "nodes.read", "ssh.read", "vault.manage", "vault.use")
	s := h.svc
	h.secrets.Consumers = map[string]credentialSource{"delivery": s.CredentialConsumers}
	create := func(name, purpose, target string) api.Credential {
		x := &sshLab{roleLab: h.roleLab, actor: h.actor, user: h.user, secrets: h.secrets}
		x.changeSecret(t, api.VaultChange{Action: "create", Name: name, Purpose: purpose}, rand.Text())
		if target != "" {
			x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "job", Target: target, MemberID: h.user.ID}, "")
		}
		return x.credential
	}
	credential := create("Build key", "connection", "")
	freeze := s.Freeze
	s.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		host, e := freeze(ctx, tx, a, id)
		host.Binding.CredentialID = credential.ID
		if id != "remote" {
			host.Binding.Trusted.Fingerprint = "private-" + id
		}
		return host, e
	}
	s.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	machine := h.target.Machine
	project := machine.ProjectID
	prof, err := s.ApplyBuild(h.actor, api.BuildApply{Profile: api.BuildProfile{ProjectID: project, Machine: machine, Name: "compile", Script: "printf hidden-script", Timeout: 60}})
	if err != nil {
		t.Fatal("profile", err)
	}
	dest, err := s.ApplyTarget(h.actor, api.TargetApply{Config: api.DeployConfig{ProjectID: project, Machine: machine, Service: "backend", Name: "Backend"}})
	if err != nil {
		t.Fatal("target", err)
	}
	if _, err = s.ApplyProjectService(h.actor, api.ProjectServiceChange{ProjectService: api.ProjectService{ProjectID: project, Service: "db", Name: "DB"}}); err != nil {
		t.Fatal(err)
	}
	database := create("Database key", "delivery", "pg.remote.source")
	verify := create("Restore key", "delivery", "pg.restore.verify")
	source := api.ProtectionDatabase{Machine: machine, Port: 5432, Database: "sensitive_name", User: "private_user", CredentialID: database.ID, Version: database.Version}
	check := source
	check.Machine.Target, check.CredentialID = "restore", verify.ID
	policy := api.ProtectionConfig{ProjectID: project, Service: "db", Storage: machine, Source: source, Verify: &check, Directory: "/data/private", RetentionDays: 5, TimeZone: "UTC"}
	policy.Storage.Target = "storage"
	if _, err = s.ProtectionSave(h.actor, policy); err != nil {
		t.Fatal("save policy", err)
	}
	out := h.credentialLocations(t, h.actor, credential, "target", "profile", "backup_storage", "backup_source", "backup_verify")
	hiddenUsage(t, out, credential.ID, database.ID, verify.ID, source.Database, source.User, policy.Directory, prof.Script, h.user.ID, h.target.Fingerprint, machine.Reference+"-"+h.user.ID)
	for _, row := range out.Current {
		if row.Kind == "target" && row.RecordID != dest.ID || row.Kind == "profile" && row.RecordID != prof.ID {
			t.Fatal("wrong object", row)
		}
	}
	h.credentialLocations(t, h.actor, database, "backup_database")
	h.credentialLocations(t, h.actor, verify, "verify_database")
	_, partial, _ := h.operator(t, "buildreader", "projects.read", "delivery.read", "delivery.build", "nodes.read", "ssh.read", "vault.manage")
	h.credentialLocations(t, partial, credential, "profile")
	h.credentialLocations(t, partial, database)
	// The frozen binding does not bypass current project/environment grants.
	use := s.Use
	s.Use = func(_ context.Context, _ *sql.Tx, _ access.Subject, m api.ProjectUse) error {
		if m.Target == "storage" {
			return access.ErrDenied
		}
		return nil
	}
	h.credentialLocations(t, h.actor, credential, "profile", "target")
	h.credentialLocations(t, h.actor, database)
	s.Use = use
	remove := dest.DeployConfig
	remove.Remove = true
	ticket, err := s.ReviewTarget(h.actor, api.TargetReview{Config: remove})
	if err != nil {
		t.Fatal("review detach", err)
	}
	if _, err = s.ApplyTarget(h.actor, api.TargetApply{Config: remove, Token: ticket.Token}); err != nil {
		t.Fatal("detach", err)
	}
	h.credentialLocations(t, h.actor, credential, "profile", "backup_storage", "backup_source", "backup_verify")
	if h.sends+h.switches != 0 {
		t.Fatal("usage performed network activity")
	}
}

func TestVaultConsumerManagedRegistries(t *testing.T) {
	h := newStagedContainerLab(t, "test", "production")
	s := h.service
	h.bind(t, h.user, h.create(t, "manageimages", "containers.bind", "containers.read", "vault.manage"), iam.Whole)
	h.secrets.Consumers = map[string]credentialSource{"containers": s.CredentialConsumers}
	ref := api.ContainerTarget{ProjectID: h.set.ProjectID}
	cfg := api.RegistryConfig{Target: ref, Host: "registry.example", Repository: "test/private", Username: "robot-owner"}
	dst, err := s.RegistryTarget(h.actor, cfg)
	if err != nil {
		t.Fatal(err)
	}
	x := &sshLab{roleLab: h.roleLab, actor: h.actor, user: h.user, secrets: h.secrets}
	x.changeSecret(t, api.VaultChange{Action: "create", Name: "registry key", Purpose: "delivery"}, rand.Text())
	x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "connection", Target: dst.Target, MemberID: h.user.ID}, "")
	save := func(in api.RegistryConfig) {
		ticket, e := s.RegistryReview(h.actor, in)
		if e != nil {
			t.Fatal("review", e)
		}
		if _, e = s.RegistryApply(h.actor, api.RegistryApply{Config: in, Token: ticket.Token}); e != nil {
			t.Fatal("apply", e)
		}
	}
	c := x.credential
	cfg.Credential, cfg.Version = c.ID, c.Version
	save(cfg)
	h.credentialLocations(t, h.actor, c, "registry")
	// An inherited default remains one setting, even on an eligible test host.
	custom, err := s.RegistryConfig(h.actor, h.source)
	if err != nil || !custom.Inherited {
		t.Fatal("inheritance", err)
	}
	save(custom)
	view := h.credentialLocations(t, h.actor, c, "registry", "host_registry")
	hiddenUsage(t, view, c.ID, cfg.Host, cfg.Repository, cfg.Username, h.user.ID, dst.Target)
	_, reader, _ := h.operator(t, "registryviewer", "vault.manage", "containers.read", "containers.image", "projects.read", "delivery.read", "delivery.artifacts")
	h.credentialLocations(t, reader, c)
	_, owner, _ := h.operator(t, "registryowner", "vault.manage", "containers.read", "containers.image", "containers.bind", "projects.read", "delivery.read", "delivery.artifacts")
	h.credentialLocations(t, owner, c, "registry")
	explicit, err := s.RegistryConfig(h.actor, h.source)
	if err != nil {
		t.Fatal(err)
	}
	save(api.RegistryConfig{Target: h.source, PolicyRevision: explicit.PolicyRevision})
	h.credentialLocations(t, h.actor, c, "registry")
	save(api.RegistryConfig{Target: ref, PolicyRevision: 1})
	h.credentialLocations(t, h.actor, c)
}
