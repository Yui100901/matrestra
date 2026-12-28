//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryGitNetworkReview(t *testing.T) {
	h := newDelivery(t, "vault.manage", "vault.use")
	var err error
	h.svc.GitSSH, err = gitTransport("10.4.0.2/32")
	if err != nil {
		t.Fatal(err)
	}
	_, manager, _ := h.operator(t, "gitmanager", "platform.modules", "projects.read", "delivery.read", "delivery.sources", "delivery.checkout")
	s := h.svc
	if _, err = s.GitNetworks(h.actor); !errors.Is(err, access.ErrDenied) {
		t.Fatal("policy read denied", err)
	}
	req := api.GitNetworkChange{Networks: []string{"10.1.0.0/24", "10.4.0.2", "fd12::a"}}
	if _, err = s.PreviewGitNetworks(h.actor, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("policy edit denied", err)
	}
	if _, err = s.ApplyGitNetworks(manager, req); !errors.Is(err, access.ErrDenied) {
		t.Fatal("applied without review", err)
	}
	project := h.set.ProjectID
	me, err := h.s.Me(manager)
	if err != nil {
		t.Fatal(err)
	}
	// Only the recorded addresses participate in policy preview. Never dial.
	err = h.db.Write(manager, func(ctx context.Context, tx *sql.Tx) error {
		for alias, ip := range map[string]string{"app": "10.1.0.1", "extra": "10.4.0.2"} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_origins(space_id,name,url,repository,username,repo_id,enabled,project_id,algorithm,fingerprint,address)
 VALUES(?,?,'git@internal.test:team/app.git','team/app','git',0,1,?,'ssh-ed25519','fixture',?)`, me.Space.ID, alias, project, ip); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := s.PreviewGitNetworks(h.admin, req)
	if err != nil || len(hidden.Sources) != 0 {
		t.Fatal("source names disclosed to platform-only admin", err)
	}
	preview, err := s.PreviewGitNetworks(manager, req)
	if err != nil || len(preview.Sources) != 2 || preview.Sources[0].Effect != "allow" || preview.Sources[1].Effect != "preset" || len(preview.Overlaps) != 1 {
		t.Fatal("network preview", err)
	}
	req.Token = preview.Token
	changed := req
	changed.Networks = []string{"10.0.0.0/8"}
	if _, err = s.ApplyGitNetworks(manager, changed); err == nil {
		t.Fatal("widening after preview")
	}
	if _, err = s.ApplyGitNetworks(h.admin, req); err == nil {
		t.Fatal("other session confirmation")
	}
	req.Networks = preview.Networks
	saved, err := s.ApplyGitNetworks(manager, req)
	if err != nil || saved.Revision != 1 || !slices.Equal(saved.Networks, []string{"10.1.0.0/24", "10.4.0.2/32", "fd12::a/128"}) {
		t.Fatal("apply", err)
	}
	if _, err = s.ApplyGitNetworks(manager, req); !errors.Is(err, access.ErrConflict) {
		t.Fatal("reused approval", err)
	}
	x := &sshLab{roleLab: h.roleLab, secrets: h.secrets, actor: h.actor, user: h.user}
	x.changeSecret(t, api.VaultChange{Action: "create", Name: "Git", Purpose: "delivery"}, "invalid-test-only-key")
	x.changeSecret(t, api.VaultChange{Action: "attach", Kind: "job", Target: "git.app", MemberID: h.user.ID}, "")
	spec := api.RepoSpec{Alias: "app", Origin: "app", Kind: "branch", Ref: "main", Directory: "app", CredentialID: x.credential.ID, Version: x.credential.Version}
	h.set.Items = []api.RepoSpec{spec}
	h.set = h.configure(t, h.set)
	revoke := api.GitNetworkChange{Revision: saved.Revision, Networks: []string{}}
	preview, err = s.PreviewGitNetworks(manager, revoke)
	if err != nil || len(preview.Sources) != 2 || preview.Sources[0].Effect != "deny" || preview.Sources[1].Effect != "preset" {
		t.Fatal("deny preview", err)
	}
	revoke.Token = preview.Token
	if _, err = s.ApplyGitNetworks(manager, revoke); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ConnectGit(h.actor, api.GitConnect{ProjectID: project, Origin: "app", CredentialID: spec.CredentialID, Version: 1}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("probe after private range withdrawn", err)
	}
	if _, err = s.Lock(h.actor, api.RepoRef{ProjectID: project, Revision: h.set.Revision}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("checkout after private range withdrawn", err)
	}
	if _, err = s.BrowseRepository(h.actor, api.RepoBrowse{ProjectID: project, Revision: h.set.Revision, Alias: "app", Action: "refs"}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("browse after private range withdrawn", err)
	}
}
