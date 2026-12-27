package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

func TestDeliverySettingsLiveSources(t *testing.T) {
	h := newDelivery(t)
	s := h.svc
	caller, err := s.Settings(h.actor, api.DeliverySettingsQuery{})
	if err != nil || caller.CanManage || len(caller.Sources) != 0 {
		t.Fatal("non-admin disclosure", err)
	}
	cfg, err := s.Settings(h.admin, api.DeliverySettingsQuery{})
	if err != nil || !cfg.CanManage || cfg.Revision != 0 || len(cfg.Sources) != 1 || cfg.Sources[0].URL != "" || cfg.Sources[0].Managed {
		t.Fatal("host defaults", err)
	}
	input := api.DeliverySettingsChange{Source: &api.DeliverySourceInput{Name: "web", URL: "https://git.example.test/team/web.git"}}
	if _, err = s.ApplySettings(h.actor, input); !errors.Is(err, access.ErrDenied) {
		t.Fatal("project grant changed settings", err)
	}
	for _, bad := range []string{"file:///etc/passwd", "https://user:password@git.example.test/team/web", "https://git.example.test/team/web?token=secret", "https://git.example.test/../web", "https://git.example.test/team%2Fweb"} {
		if _, err = s.ApplySettings(h.admin, api.DeliverySettingsChange{Source: &api.DeliverySourceInput{Name: "web", URL: bad}}); !errors.Is(err, access.ErrInvalid) {
			t.Fatal("unsafe clone URL", err)
		}
	}
	cfg, err = s.ApplySettings(h.admin, input)
	if err != nil || cfg.Revision != 1 || len(cfg.Sources) != 2 || cfg.Sources[1].Repository != "team/web" || !cfg.Sources[1].Managed {
		t.Fatal("add source", err)
	}
	if _, err = s.ApplySettings(h.admin, input); !errors.Is(err, access.ErrConflict) {
		t.Fatal("stale revision", err)
	}
	p, err := s.Repositories(h.actor, api.ProjectRef{ID: h.set.ProjectID})
	if err != nil || len(p.Origins) != 2 || p.Origins[1].Name != "web" {
		t.Fatal("new source not available", err)
	}
	h.set.Items[0].Origin = "web"
	h.set = h.configure(t, h.set)
	input.Revision, input.Remove = 1, true
	if _, err = s.ApplySettings(h.admin, input); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Lock(h.actor, api.RepoRef{ProjectID: h.set.ProjectID, Revision: h.set.Revision}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("retired origin admitted", err)
	}
	input.Revision, input.Remove, input.Source.URL = 2, false, "https://other.example.test/team/web.git"
	if _, err = s.ApplySettings(h.admin, input); !errors.Is(err, access.ErrConflict) {
		t.Fatal("redirected alias", err)
	}
}

func TestDeliverySettingsSharedHost(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure")
	s := h.svc
	s.Hosts = nil
	freeze := s.Freeze
	trusted := false
	s.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		if trusted {
			v.Binding.State = "trusted"
			v.Binding.Observed = v.Binding.Trusted
		}
		return v, err
	}
	role := api.DeliveryHostInput{NodeID: h.target.Machine.Target, Build: true, Deploy: true, Stage: "test", Root: "/srv/test"}
	in := api.DeliverySettingsChange{Host: &role}
	if _, err := s.ApplySettings(h.admin, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unverified SSH", err)
	}
	trusted = true
	cfg, err := s.ApplySettings(h.admin, in)
	if err != nil || len(cfg.Hosts) != 1 || !cfg.Hosts[0].Build || !cfg.Hosts[0].Deploy {
		t.Fatal("shared test host", err)
	}
	profile := api.BuildProfile{Name: "compile", ProjectID: h.set.ProjectID, Machine: h.target.Machine, Script: "echo ok", Timeout: 30}
	if _, err = s.ApplyBuild(h.actor, api.BuildApply{Profile: profile}); err != nil {
		t.Fatal("save build", err)
	}
	c := h.target.DeployConfig
	c.ID, c.Revision = "", 0
	target, err := s.ApplyTarget(h.actor, api.TargetApply{Config: c})
	if err != nil || target.Path != "/srv/test/app" || target.Stage != "test" {
		t.Fatal("save deployment", err)
	}
	h.target = target
	ref := h.enqueue(t)
	h.worker.Cycle(t.Context())
	result, err := s.InspectDeployment(h.actor, ref)
	if err != nil || result.Status != "success" || h.sends != 1 || h.switches != 1 || result.Artifact.ID != h.file.ID {
		t.Fatal("test host transfer", result.Status, h.sends, h.switches, err)
	}
	in.Revision = cfg.Revision
	role.Stage, role.Probe = "production", "/usr/local/bin/check"
	if _, err = s.ApplySettings(h.admin, in); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("production builder", err)
	}
	role.Build = false
	cfg, err = s.ApplySettings(h.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyBuild(h.actor, api.BuildApply{Profile: profile}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("former builder still admitted", err)
	}
	if _, err = s.PreviewDeploy(h.actor, h.input()); !errors.Is(err, access.ErrConflict) {
		t.Fatal("former test target still admitted", err)
	}
	if err = h.db.Write(t.Context(), func(ctx context.Context, tx *sql.Tx) error {
		return hostpolicy.CheckOperation(ctx, tx, nil, cfg.Hosts[0].Fingerprint, "command")
	}); !errors.Is(err, access.ErrDenied) {
		t.Fatal("operations did not honor production pin", err)
	}
	role = api.DeliveryHostInput{NodeID: "alias", Build: true}
	in.Revision = cfg.Revision
	if _, err = s.ApplySettings(h.admin, in); !errors.Is(err, access.ErrConflict) {
		t.Fatal("builder alias of production host", err)
	}
}
