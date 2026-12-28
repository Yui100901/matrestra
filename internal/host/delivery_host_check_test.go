//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestDeliveryHostCheck(t *testing.T) {
	h := newTransfers(t, "test", "delivery.configure")
	m := h.target.Machine
	check := func(build, deploy string) {
		t.Helper()
		v, err := h.svc.HostCheck(h.actor, m)
		if err != nil || v.Build != build || v.Deploy != deploy || h.sends != 0 || h.switches != 0 {
			t.Fatalf("check %v %v want %s %s", v, err, build, deploy)
		}
	}
	check("disabled", "test")
	h.svc.Builders = []domain.Builder{{Space: h.space, User: "ci", Fingerprint: h.target.Fingerprint}}
	check("ready", "test")
	h.svc.Builders = nil
	h.svc.Hosts[0].Stage = "production"
	check("production", "production")
	h.svc.Hosts = nil
	check("disabled", "disabled")
	freeze := h.svc.Freeze
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (remote.Target, error) {
		v, err := freeze(ctx, tx, a, id)
		v.Binding.User = "root"
		return v, err
	}
	check("root", "disabled")
	h.svc.Freeze = func(context.Context, *sql.Tx, access.Subject, string) (remote.Target, error) {
		return remote.Target{}, access.ErrDenied
	}
	check("ssh", "ssh")
	h.svc.Use = func(context.Context, *sql.Tx, access.Subject, api.ProjectUse) error { return access.ErrConflict }
	check("reference", "reference")
	m.Field = "secret"
	if _, err := h.svc.HostCheck(h.actor, m); !errors.Is(err, access.ErrInvalid) {
		t.Fatalf("invalid field: %v", err)
	}
}

func TestDeliveryHostCheckHidesOtherRoles(t *testing.T) {
	h := newTransfers(t, "test")
	v, err := h.svc.HostCheck(h.actor, h.target.Machine)
	if err != nil || v.Build != "" || v.Deploy != "test" {
		t.Fatal(v, err)
	}
}
