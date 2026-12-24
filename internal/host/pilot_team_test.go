//go:build delivery || containers || complete

package host

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	iam "github.com/Yui100901/matrestra/internal/modules/iam/domain"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	"github.com/Yui100901/matrestra/internal/modules/projects"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
)

type pilotTeam struct {
	*buildLab
	dev, qa, publisher, reviewer context.Context
	testerID                     string
	test, one, two               api.DeployTarget
	hooks                        map[string]api.Credential
	service                      string
}

func pilotSetup(t *testing.T) *pilotTeam {
	t.Helper()
	r := featureFixture(t, catalog.Bundle, projects.Bundle, nodes.Bundle, vault.Bundle, remote.Bundle, engine.Bundle, delivery.Bundle)
	r.bus.Now = time.Now
	common := []string{"nodes.read", "ssh.read", "ssh.use", "vault.use", "catalog.read", "projects.read", "projects.automate", "delivery.read", "delivery.artifacts"}
	developer, dev, grant := r.operator(t, "developer", append(common, "projects.create", "projects.link", "projects.manage", "delivery.sources", "delivery.checkout", "delivery.configure", "delivery.build", "delivery.trigger", "engine.create", "engine.read", "engine.edit", "engine.publish", "engine.run", "engine.rules")...)
	tester, qa, setup := r.operator(t, "tester", append(common, "nodes.types", "nodes.define", "nodes.create", "nodes.manage", "ssh.probe", "ssh.manage", "ssh.observe", "ssh.trust", "vault.manage", "delivery.targets")...)
	publisher, pub, _ := r.operator(t, "publisher", append(common, "delivery.request", "delivery.execute", "delivery.rollback")...)
	approver, reviewer, _ := r.operator(t, "approver", "projects.read", "delivery.read", "delivery.artifacts", "delivery.approve")
	h := &projectLab{roleLab: r, service: projectService(r.runtime()), ctx: dev}
	b, p := registerBuildHosts(t, h, tester, qa, []string{"build", "test", "prod1", "prod2"})
	team := &pilotTeam{buildLab: b, dev: dev, qa: qa, testerID: tester.ID, publisher: pub, reviewer: reviewer, service: p4File(t, "service"), hooks: map[string]api.Credential{}}

	// The publishing clone is local. The driver checks its head against the
	// actual Gitea branch after every push, before the consumer runs.
	origins := gitstore.Registry{}
	set := api.RepoSet{ProjectID: p.ID}
	secrets := b.machines["build"].secrets
	for _, job := range pilotJobs() {
		name, alias := job.name, job.alias
		id, err := strconv.ParseInt(p4File(t, name+".id"), 10, 64)
		if err != nil || id < 1 {
			t.Fatal("repository id", err)
		}
		path := filepath.Join(os.Getenv("MATRESTRA_P4_FIXTURE"), name)
		origins[alias] = gitstore.Origin{URL: (&url.URL{Scheme: "file", Path: path}).String(), Repository: "drill/" + name, ID: id, Space: b.space}
		set.Items = append(set.Items, api.RepoSpec{Alias: alias, Origin: alias, Directory: alias, Kind: "branch", Ref: "main"})
		x := &sshLab{roleLab: r, secrets: secrets, actor: qa, user: tester}
		x.changeSecret(t, api.VaultChange{Action: "create", Name: "签名" + alias, Purpose: "integration"}, p4File(t, "hook."+name+".key"))
		x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "job", Target: "hook." + p.ID + "." + alias, MemberID: developer.ID}, "")
		team.hooks[alias] = x.credential
	}
	s := &ship.Service{Runtime: r.runtime(), Vault: secrets, Origins: origins, Project: projectapp.Workspace}
	b.deliveryLab = &deliveryLab{projectLab: h, svc: s, actor: dev, user: developer, role: grant, secrets: secrets}
	b.set = b.configure(t, set)
	b.installProviders(t)
	b.policy("test", "test", "")
	b.svc.Hosts[0].Root = "/srv/bridge"
	b.policy("prod1", "production", "/usr/local/bin/check-release")
	b.policy("prod2", "production", "/usr/local/bin/check-release")
	b.actor = qa
	team.test = b.target(t, "test", team.service)
	team.one = b.target(t, "prod1", team.service)
	team.two = b.target(t, "prod2", team.service)
	b.actor = dev

	// Remove enrollment access before any build, deployment or handover.
	for _, key := range []string{"build", "prod1", "prod2"} {
		host := b.machines[key]
		recipient, actor := publisher, pub
		if key == "build" {
			recipient, actor = developer, dev
		}
		host.changeSecret(t, api.VaultChange{Action: "attach", Kind: "connection", Target: host.config.EndpointID, MemberID: recipient.ID}, "")
		refs, err := secrets.References(qa)
		if err != nil {
			t.Fatal(err)
		}
		removed := false
		for _, ref := range refs {
			if ref.CredentialID == host.credential.ID && ref.State == "active" {
				host.changeSecret(t, api.VaultChange{Action: "withdraw", ReferenceID: ref.ReferenceID}, "")
				removed = true
			}
		}
		if !removed {
			t.Fatal("enrollment grant still active", key)
		}
		host.user, host.actor = recipient, actor
	}
	if err := r.s.Withdraw(r.admin, withdraw(setup)); err != nil {
		t.Fatal(err)
	}
	r.bind(t, tester, r.create(t, "testing", append(common, "delivery.deploy", "delivery.migrate", "delivery.handover", "engine.read", "engine.run", "engine.rules")...), iam.Whole)
	for ctx, want := range map[context.Context]int{dev: 3, qa: 1, pub: 2} {
		refs, err := secrets.References(ctx)
		active := 0
		for _, ref := range refs {
			if ref.State == "active" {
				active++
			}
		}
		if err != nil || active != want {
			t.Fatal("credential scope", active, want, err)
		}
	}
	t.Log("project", p.ID, "management", r.owner.ID, "development", developer.ID, "test", tester.ID, "publication", publisher.ID, "approval", approver.ID)
	t.Log("service", team.service, "test", team.test.ID, "prod1", team.one.ID, "prod2", team.two.ID)
	return team
}
