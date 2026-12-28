package host

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func TestVaultConsumerOwnOps(t *testing.T) {
	h := operations(t)
	_, actor, _ := h.operator(t, "credops", "ops.read", "ops.command", "nodes.read", "ssh.read", "ssh.use", "vault.manage", "vault.use")
	v, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	x := &sshLab{roleLab: h.roleLab, actor: actor, secrets: v}
	x.changeSecret(t, api.VaultChange{Action: "create", Name: "Ops access", Purpose: "connection"}, rand.Text())
	ref := api.VaultUsageQuery{ID: x.credential.ID, Revision: x.credential.Revision}
	v.Consumers = map[string]credentialSource{"ops": h.svc.CredentialConsumers}
	freeze := h.svc.Freeze
	h.svc.Freeze = func(ctx context.Context, tx *sql.Tx, a access.Subject, id string) (contract.Target, error) {
		f, e := freeze(ctx, tx, a, id)
		f.Binding.CredentialID = ref.ID
		return f, e
	}
	plan := applyOps(t, h.svc, actor, api.OpsChange{Action: "save", Definition: sampleOps()}).PlanID
	run := applyOps(t, h.svc, actor, api.OpsChange{Action: "run", Definition: sampleOps()}).RunID
	applyOps(t, h.svc, h.actor, api.OpsChange{Action: "run", Definition: sampleOps()})
	out, err := v.Usage(actor, ref)
	if err != nil || len(out.Current) != 1 || out.Current[0].ID != plan || len(out.History) != 1 || out.History[0].ID != run || out.History[0].At == 0 {
		t.Fatal("own frozen jobs", out, err)
	}
	raw, _ := json.Marshal(out)
	if bytes.Contains(raw, []byte("uptime")) || bytes.Contains(raw, []byte("host-a")) {
		t.Fatal("exposed job detail")
	}
	_, other, _ := h.operator(t, "credobserver", "ops.read", "nodes.read", "ssh.read", "vault.manage")
	out, err = v.Usage(other, ref)
	if err != nil || len(out.Current)+len(out.History) != 0 {
		t.Fatal("other member saw job history", out, err)
	}
}

func TestVaultConsumerSSHScopeAndRotation(t *testing.T) {
	addr, password, pin := systemHost(t, historyFixture("6.8"))
	h := setupSSHFeatures(t, addr, "operator", password, nil)
	h.observe(t, pin)
	h.applySSH(t, api.SSHChange{Action: "trust", Identity: h.binding.Observed})
	v := h.secrets
	v.Consumers = map[string]credentialSource{"ssh": h.svc.CredentialConsumers}
	v.Checks = map[string]credentialCheck{"ssh": h.svc.VerifyCredentialConsumer}
	ref := api.VaultUsageQuery{ID: h.credential.ID, Revision: h.credential.Revision}
	check := func(actor context.Context, count int, verify bool) api.VaultConsumer {
		t.Helper()
		out, err := v.Usage(actor, ref)
		if err != nil || len(out.Current) != count || len(out.History) != 0 {
			t.Fatalf("usage %v %v", out, err)
		}
		if count == 0 {
			return api.VaultConsumer{}
		}
		row := out.Current[0]
		if row.Kind != "ssh" || row.ID != h.binding.NodeID || row.Version != 1 || row.CanVerify != verify {
			t.Fatalf("location %v", row)
		}
		raw, _ := json.Marshal(out)
		for _, s := range []string{password, pin, addr, "operator", h.user.ID, h.config.EndpointID} {
			if bytes.Contains(raw, []byte(s)) {
				t.Fatal("credential usage contained private data")
			}
		}
		return row
	}
	row := check(h.actor, 1, true)
	in := api.VaultConsumerCheck{Credential: ref, Location: row.VaultLocation}
	_, unscoped, _ := h.operator(t, "credonly", "vault.manage", "vault.use")
	_, reader, _ := h.operator(t, "credreader", "vault.manage", "nodes.read", "ssh.read")
	_, noGrant, _ := h.operator(t, "crednogrant", "vault.manage", "nodes.read", "ssh.read", "ssh.probe", "vault.use")
	_, denied, _ := h.operator(t, "credview", "nodes.read", "ssh.read", "ssh.probe", "vault.use")
	check(unscoped, 0, false)
	check(reader, 1, false)
	check(noGrant, 1, false)
	if _, err := v.Usage(denied, ref); err == nil {
		t.Fatal("missing vault.manage admitted")
	}
	for _, actor := range []context.Context{unscoped, reader, noGrant, denied} {
		if _, err := v.VerifyConsumer(actor, in); err == nil {
			t.Fatal("connection permitted without all grants")
		}
	}
	wrong := in
	wrong.Location.NodeRevision++
	if _, err := v.VerifyConsumer(h.actor, wrong); !errors.Is(err, access.ErrDenied) {
		t.Fatal("unregistered revision", err)
	}
	result, err := v.VerifyConsumer(h.actor, in)
	if err != nil || result.Status != "connected" || result.CheckedAt == 0 {
		t.Fatalf("result %v %v", result, err)
	}
	check(reader, 1, false)
	// Rotate during a subsequent check. No pre-rotation result survives.
	v.Checks["ssh"] = func(context.Context, api.VaultLocation) (string, error) {
		h.changeSecret(t, api.VaultChange{Action: "rotate"}, rand.Text())
		return "connected", nil
	}
	if result, err = v.VerifyConsumer(h.actor, in); !errors.Is(err, access.ErrConflict) || result.Status != "" {
		t.Fatal("result survived rotation", result, err)
	}
	ref.Revision = h.credential.Revision
	check(h.actor, 1, false)
	in.Credential = ref
	if _, err = v.VerifyConsumer(h.actor, in); !errors.Is(err, access.ErrDenied) {
		t.Fatal("stale binding verified", err)
	}
}
