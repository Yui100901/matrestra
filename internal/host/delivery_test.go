package host

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery"
	ship "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/engine"
	"github.com/Yui100901/matrestra/internal/modules/nodes"
	projectapp "github.com/Yui100901/matrestra/internal/modules/projects/app"
	sshmod "github.com/Yui100901/matrestra/internal/modules/ssh"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type deliveryLab struct {
	*projectLab
	svc     *ship.Service
	actor   context.Context
	user    api.Member
	role    api.Binding
	set     api.RepoSet
	dir     string
	secrets *vaultapp.Service
}

func fixtureGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_AUTHOR_NAME=fixture", "GIT_COMMITTER_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.test", "GIT_COMMITTER_EMAIL=fixture@example.test")
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(args[0], err)
	}
	return strings.TrimSpace(string(b))
}
func commitSource(t *testing.T, dir, content string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "demo.txt"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, dir, "add", "demo.txt")
	fixtureGit(t, dir, "commit", "-qm", "fixture")
	return fixtureGit(t, dir, "rev-parse", "HEAD")
}
func newDelivery(t *testing.T, extra ...string) *deliveryLab {
	t.Helper()
	h := newProjectLab(t, nodes.Bundle, vault.Bundle, sshmod.Bundle, engine.Bundle, delivery.Bundle)
	id := h.changeProject(t, api.ProjectChange{Action: "create", Name: "demo"}).ID
	user, actor, binding := h.operator(t, "integrator", append([]string{"delivery.read", "delivery.sources", "delivery.checkout", "projects.read"}, extra...)...)
	return localRepository(t, h, id, user, actor, binding)
}
func localRepository(t *testing.T, h *projectLab, id string, user api.Member, actor context.Context, binding api.Binding) *deliveryLab {
	t.Helper()
	dir := t.TempDir()
	fixtureGit(t, dir, "init", "--initial-branch=main", "-q")
	commitSource(t, dir, "first")
	path := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	origins := gitstore.Registry{"local": gitstore.Origin{URL: (&url.URL{Scheme: "file", Path: path}).String(), Repository: "demo/app", ID: 97}}
	secrets, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	s := &ship.Service{Runtime: h.runtime(), Vault: secrets, Origins: origins, Project: projectapp.Workspace}
	lab := &deliveryLab{projectLab: h, svc: s, actor: actor, user: user, role: binding, dir: dir, secrets: secrets}
	lab.set = lab.configure(t, api.RepoSet{ProjectID: id, Items: []api.RepoSpec{{Alias: "app", Origin: "local", Directory: "src", Kind: "branch", Ref: "main"}}})
	return lab
}
func (h *deliveryLab) configure(t *testing.T, d api.RepoSet) api.RepoSet {
	t.Helper()
	in := api.RepoApply{Set: d}
	if d.Revision > 0 {
		impact, err := h.svc.PreviewSources(h.actor, d)
		if err != nil {
			t.Fatal(err)
		}
		if impact.RequiresConfirmation {
			review, err := h.svc.Review(h.actor, api.RepoReview{Set: d})
			if err != nil {
				t.Fatal(err)
			}
			in.Token = review.Token
		}
	}
	v, err := h.svc.Apply(h.actor, in)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
func TestDeliveryRepositorySelectionUsesSourceRevision(t *testing.T) {
	h := newDelivery(t)
	id := h.set.ProjectID
	locked, err := h.svc.Lock(h.actor, api.RepoRef{ProjectID: id, Revision: h.set.Revision})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		for _, k := range []string{"", locked.ID} {
			list, err := h.svc.RepositoryHistory(h.actor, api.RepoHistoryQuery{ProjectID: id, ID: k, ForRun: true})
			if err != nil || len(list.Items) != want || want == 1 && list.Items[0].ID != locked.ID {
				t.Fatal("runnable set", k, want, list, err)
			}
		}
	}
	check(1)
	p := h.changeProject(t, api.ProjectChange{Action: "environment", Name: "Lab", ProjectID: id, Revision: 1})
	h.changeProject(t, api.ProjectChange{Action: "edit", Name: "Renamed", Description: "Station", ProjectID: id, Revision: p.Revision})
	check(1)
	_, other, _ := h.operator(t, "someone", "projects.read", "delivery.read", "delivery.checkout")
	if list, err := h.svc.RepositoryHistory(other, api.RepoHistoryQuery{ProjectID: id, ForRun: true}); err != nil || len(list.Items) != 0 {
		t.Fatal("other member", list, err)
	}
	next := h.set
	next.Items[0].Directory = "renamed"
	h.configure(t, next)
	check(0)
	if list, err := h.svc.RepositoryHistory(h.actor, api.RepoHistoryQuery{ProjectID: id}); err != nil || len(list.Items) != 1 {
		t.Fatal("audit history", list, err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.RepositoryHistory(h.actor, api.RepoHistoryQuery{ProjectID: id, ForRun: true}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
}

func TestDeliveryRepositoryLocks(t *testing.T) {
	h := newDelivery(t)
	in := api.RepoRef{ProjectID: h.set.ProjectID, Revision: 1}
	pin, err := h.svc.Lock(h.actor, in)
	if err != nil || pin.Revision != 1 || len(pin.Digest) != 64 || len(pin.Pins) != 1 || pin.Pins[0].Commit != fixtureGit(t, h.dir, "rev-parse", "HEAD") {
		t.Fatal("lock", err)
	}
	commitSource(t, h.dir, "second")
	fresh, err := h.svc.Lock(h.actor, in)
	if err != nil || fresh.Digest == pin.Digest || pin.Pins[0].Commit == fresh.Pins[0].Commit {
		t.Fatal("changed", err)
	}
	_, reader, _ := h.operator(t, "viewer", "projects.read", "delivery.read")
	page, err := h.svc.Repositories(reader, api.ProjectRef{ID: in.ProjectID})
	if err != nil || page.CanCheckout || page.CanManage || len(page.Locks) != 2 {
		t.Fatal("reader", err)
	}
	if _, err := h.svc.Lock(reader, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("read-only", err)
	}
	h.configure(t, h.set)
	if _, err := h.svc.Lock(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale", err)
	}
	in.Revision++
	source := h.svc.Origins["local"]
	source.Repository = "replacement/repo"
	h.svc.Origins["local"] = source
	if _, err := h.svc.Lock(h.actor, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("source replacement", err)
	}
	if err := h.s.Withdraw(h.admin, withdraw(h.role)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Lock(h.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("revoked", err)
	}
}
