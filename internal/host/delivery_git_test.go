//go:build delivery || containers || complete

package host

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/delivery/testdata/sshgit"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliverySSHGit(t *testing.T) {
	h := newDelivery(t, "vault.manage", "vault.use")
	var err error
	h.svc.GitSSH, err = gitTransport("")
	if err != nil {
		t.Fatal(err)
	}
	_, manager, _ := h.operator(t, "gitmanager", "platform.modules", "projects.read", "delivery.read", "delivery.sources", "delivery.checkout", "vault.use")
	src, err := sshgit.Start(h.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	sha := fixtureGit(t, h.dir, "rev-parse", "HEAD")
	fixtureGit(t, h.dir, "branch", "release/stable")
	fixtureGit(t, h.dir, "tag", "-a", "v1", "-m", "signed off")
	project := h.set.ProjectID
	other := h.changeProject(t, api.ProjectChange{Action: "create", Name: "other"}).ID
	obs := api.GitObserve{ProjectID: project, Name: "ssh_demo", URL: src.URL}
	if _, err = h.svc.ObserveGit(manager, obs); !errors.Is(err, gitstore.ErrSource) {
		t.Fatal("default policy allowed loopback", err)
	}
	for _, bad := range []string{"127.0.0.1", "0.0.0.0/0", "::/0", "::ffff:127.0.0.1/128"} {
		if _, err = gitTransport(bad); err == nil {
			t.Fatal("invalid SSH network", bad)
		}
	}
	h.svc.GitSSH = gitTransportFor([]netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")})
	if _, err = h.svc.ObserveGit(h.actor, obs); !errors.Is(err, access.ErrDenied) {
		t.Fatal("project grant probed a new address", err)
	}
	if _, err = h.svc.ApplySettings(manager, api.DeliverySettingsChange{Source: &api.DeliverySourceInput{ProjectID: project, Name: obs.Name, URL: src.URL}}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("missing observation", err)
	}
	seen, err := h.svc.ObserveGit(manager, obs)
	if err != nil || seen.Fingerprint != src.Fingerprint || src.Auth.Load() != 0 || seen.Ticket.Token == "" {
		t.Fatal("pre-authentication observation", err)
	}
	change := api.DeliverySourceInput{ProjectID: project, Name: obs.Name, URL: src.URL, Algorithm: seen.Algorithm, Fingerprint: seen.Fingerprint, Address: seen.Address, Observation: seen.Ticket.Token}
	for _, tamper := range []func(*api.DeliverySourceInput){
		func(in *api.DeliverySourceInput) { in.URL += "2" },
		func(in *api.DeliverySourceInput) { in.Fingerprint += "2" },
		func(in *api.DeliverySourceInput) { in.Address = "10.1.2.3" },
		func(in *api.DeliverySourceInput) { in.Name = "other" },
		func(in *api.DeliverySourceInput) { in.ProjectID = other },
		func(in *api.DeliverySourceInput) { in.ProjectID = "" },
		func(in *api.DeliverySourceInput) { in.Observation = "" },
	} {
		in := change
		tamper(&in)
		if _, err = h.svc.ApplySettings(manager, api.DeliverySettingsChange{Source: &in}); err == nil {
			t.Fatal("substituted observation accepted")
		}
	}
	saved, err := h.svc.ApplySettings(manager, api.DeliverySettingsChange{Source: &change})
	if err != nil || len(saved.Sources) != 2 || saved.Sources[1].Fingerprint != seen.Fingerprint || saved.Sources[1].Username != "git" {
		t.Fatal("save", err)
	}
	x := &sshLab{roleLab: h.roleLab, secrets: h.secrets, actor: h.actor, user: h.user}
	x.changeSecret(t, api.VaultChange{Action: "create", Name: "Git key", Purpose: "delivery"}, string(src.Key))
	probe := api.GitConnect{ProjectID: project, Origin: obs.Name, CredentialID: x.credential.ID, Version: x.credential.Version}
	denied := func(actor context.Context, in api.GitConnect) {
		t.Helper()
		before := src.Auth.Load()
		if _, err := h.svc.ConnectGit(actor, in); !errors.Is(err, access.ErrDenied) || src.Auth.Load() != before {
			t.Fatal("unauthorized connection", err)
		}
	}
	denied(h.actor, probe)
	x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "job", Target: "git." + obs.Name, MemberID: h.user.ID}, "")
	denied(manager, probe)
	_, read, _ := h.operator(t, "gitreader", "projects.read", "delivery.read", "delivery.checkout", "vault.use")
	denied(read, probe)
	cross := probe
	cross.ProjectID = other
	denied(h.actor, cross)
	for _, id := range []string{other, ""} {
		settings, err := h.svc.Settings(manager, api.DeliverySettingsQuery{ProjectID: id})
		if err != nil || len(settings.Sources) != 1 {
			t.Fatal("other project settings reveal origin", err)
		}
	}
	otherPage, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: other})
	if err != nil || len(otherPage.Origins) != 1 {
		t.Fatal("other project origin selector", err)
	}
	spec := api.RepoSpec{Alias: "demo", Origin: obs.Name, Kind: "branch", Ref: "release/stable", Directory: "demo", CredentialID: probe.CredentialID, Version: probe.Version}
	if _, err = h.svc.Apply(h.actor, api.RepoApply{Set: api.RepoSet{ProjectID: other, Items: []api.RepoSpec{spec}}}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("other project forged origin", err)
	}
	if src.Auth.Load() != 0 {
		t.Fatal("used key before connection")
	}
	refs, err := h.svc.ConnectGit(h.actor, probe)
	if err != nil || refs.Failure != "" || refs.DefaultBranch != "main" || refs.Branches != 2 || refs.Tags != 1 || !slices.Contains(refs.Refs, api.RepoBrowserRef{Kind: "tag", Name: "v1", Commit: sha}) {
		t.Fatal("probe", err, refs, src.Auth.Load(), src.Requests.Load())
	}
	page, err := h.svc.Repositories(h.actor, api.ProjectRef{ID: project})
	if err != nil || len(page.Locks) != 0 || page.Set.Revision != h.set.Revision || !page.Origins[1].SSH {
		t.Fatal("probe mutated project", err)
	}
	filter := probe
	filter.RefType, filter.Query = "branch", "stable"
	refs, err = h.svc.ConnectGit(h.actor, filter)
	if err != nil || len(refs.Refs) != 1 || refs.Refs[0].Name != "release/stable" {
		t.Fatal("filtered branch", err)
	}
	h.set.Items = []api.RepoSpec{spec}
	h.set = h.configure(t, h.set)
	browse := api.RepoBrowse{ProjectID: project, Revision: h.set.Revision, Alias: "demo", Action: "file", Path: "demo.txt"}
	tree, err := h.svc.BrowseRepository(h.actor, browse)
	if err != nil || tree.Failure != "" || tree.Commit != sha || tree.Content != "first" {
		t.Fatal("ssh browse", err, tree.Failure)
	}
	ref := api.RepoRef{ProjectID: project, Revision: h.set.Revision}
	lock, err := h.svc.Lock(h.actor, ref)
	if err != nil || len(lock.Pins) != 1 || lock.Pins[0].Commit != sha || lock.Pins[0].CredentialVersion != 1 {
		t.Fatal("ssh lock", err)
	}
	h.secrets.Consumers = map[string]credentialSource{"delivery": h.svc.CredentialConsumers}
	h.secrets.Checks = map[string]credentialCheck{"repository": h.svc.VerifyCredentialConsumer}
	credential := api.VaultUsageQuery{ID: x.credential.ID, Revision: x.credential.Revision}
	usage, err := h.secrets.Usage(h.actor, credential)
	if err != nil || len(usage.Current) != 1 || !usage.Current[0].CanVerify || len(usage.History) != 1 || usage.History[0].RecordID != lock.ID {
		t.Fatal("registered source and lock", usage, err)
	}
	request := api.VaultConsumerCheck{Credential: credential, Location: usage.Current[0].VaultLocation}
	if checked, e := h.secrets.VerifyConsumer(h.actor, request); e != nil || checked.Status != "connected" {
		t.Fatal("registered source check", checked, e)
	}
	_, colleague, _ := h.operator(t, "gitcolleague", "projects.read", "delivery.read", "vault.manage")
	if view, e := h.secrets.Usage(colleague, credential); e != nil || len(view.Current) != 1 || view.Current[0].CanVerify || len(view.History) != 0 {
		t.Fatal("other member's locks", view, e)
	}
	_, blocked, _ := h.operator(t, "gitblocked", "vault.manage")
	if view, e := h.secrets.Usage(blocked, credential); e != nil || len(view.Current)+len(view.History) != 0 {
		t.Fatal("project permissions", view, e)
	}
	private, _ := json.Marshal(usage)
	for _, s := range []string{src.URL, src.Fingerprint, seen.Address, seen.Ticket.Token, sha, h.user.ID} {
		if strings.Contains(string(private), s) {
			t.Fatal("repository details escaped")
		}
	}
	metadata, _ := json.Marshal([]any{saved, refs, tree, lock, page})
	if strings.Contains(string(metadata), "PRIVATE KEY") || strings.Contains(string(metadata), seen.Ticket.Token) {
		t.Fatal("credential or observation leaked")
	}
	attempts := src.Auth.Load()
	if err = src.Rotate(); err != nil {
		t.Fatal(err)
	}
	if checked, e := h.secrets.VerifyConsumer(h.actor, request); e != nil || checked.Status != "failed" || src.Auth.Load() != attempts {
		t.Fatal("failed check returned success or authenticated", checked, e)
	}
	got, err := h.svc.ConnectGit(h.actor, probe)
	if err != nil || got.Failure != "host_key" || src.Auth.Load() != attempts {
		t.Fatal("host key mismatch authenticated", got.Failure, err)
	}
	if _, err = h.svc.Lock(h.actor, ref); !errors.Is(err, gitstore.ErrSSHIdentity) || src.Auth.Load() != attempts {
		t.Fatal("changed host key accepted", err)
	}
	obs.Revision = saved.Revision
	replacement, err := h.svc.ObserveGit(manager, obs)
	if err != nil {
		t.Fatal(err)
	}
	change.Fingerprint, change.Observation = replacement.Fingerprint, replacement.Ticket.Token
	if _, err = h.svc.ApplySettings(manager, api.DeliverySettingsChange{Source: &change, Revision: obs.Revision}); !errors.Is(err, access.ErrConflict) {
		t.Fatal("redirected existing credential grant", err)
	}
	x.changeSecret(t, api.VaultChange{Action: "pause"}, "")
	denied(h.actor, probe)
	if _, err = h.svc.Lock(h.actor, ref); !errors.Is(err, access.ErrDenied) {
		t.Fatal("paused credential lock", err)
	}
}
