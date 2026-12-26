package host

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/vault"
	vaultapp "github.com/Yui100901/matrestra/internal/modules/vault/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Match the two unencrypted key formats accepted by the SSH adapter. Generate
// disposable keys for each test and never include material in failure output.
func TestVaultSSHFilePreservesBytesAndAuthority(t *testing.T) {
	h := featureFixture(t, vault.Bundle)
	_, manager, _ := h.operator(t, "manager", "vault.manage", "platform.audit")
	member, user, _ := h.operator(t, "consumer", "vault.use")
	_, other, _ := h.operator(t, "other", "vault.use")
	s, err := vaultapp.New(h.runtime(), h.keyFor(t, vaultapp.KeyPurpose))
	if err != nil {
		t.Fatal(err)
	}
	create := api.VaultChange{Action: "create", Name: "连接密钥", Purpose: "connection"}
	if _, err := s.Apply(manager, api.VaultApply{Change: create, Value: "\xff"}); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("invalid UTF-8 accepted")
	}

	var credential api.Credential
	var previous api.VaultUse
	for version := int64(1); version <= 2; version++ {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		want, err := ssh.NewPublicKey(public)
		if err != nil {
			t.Fatal(err)
		}
		var material []byte
		if version == 1 {
			raw, err := x509.MarshalPKCS8PrivateKey(private)
			if err != nil {
				t.Fatal(err)
			}
			material = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})
		} else {
			key, err := ssh.MarshalPrivateKey(private, "")
			if err != nil {
				t.Fatal(err)
			}
			material = bytes.ReplaceAll(pem.EncodeToMemory(key), []byte("\n"), []byte("\r\n"))
		}
		flat := bytes.Join(bytes.FieldsFunc(material, func(c rune) bool { return c == '\r' || c == '\n' }), nil)
		if _, err := ssh.ParsePrivateKey(flat); err == nil {
			t.Fatal("flattened key unexpectedly parsed")
		}
		save := api.VaultApply{Change: create, Value: string(material)}
		if version == 2 {
			save.Change = api.VaultChange{Action: "rotate", ID: credential.ID, Revision: credential.Revision}
			if _, err := s.Apply(manager, save); err == nil {
				t.Fatal("rotation without identity")
			}
			ticket, err := s.Review(manager, api.VaultReview{Change: save.Change, Value: save.Value, Proof: operatorProof()})
			if err != nil {
				t.Fatal(err)
			}
			save.Token = ticket.Token
			modified := save
			modified.Value = string(bytes.ReplaceAll(material, []byte("\r\n"), []byte("\n")))
			if _, err := s.Apply(manager, modified); !errors.Is(err, access.ErrConflict) {
				t.Fatal("line-ending substitution accepted")
			}
		}
		if _, err := s.Apply(user, save); !errors.Is(err, access.ErrDenied) {
			t.Fatal("consumer modified vault")
		}
		credential, err = s.Apply(manager, save)
		if err != nil || credential.Version != version {
			t.Fatal("version write", err)
		}
		if version == 2 && !errors.Is(s.Probe(user, previous), access.ErrDenied) {
			t.Fatal("old reference followed rotation")
		}
		assign := api.VaultChange{Action: "attach", ID: credential.ID, Revision: credential.Revision,
			Kind: "connection", Target: "endpoint", MemberID: member.ID}
		ticket, err := s.Review(manager, api.VaultReview{Change: assign, Proof: operatorProof()})
		if err != nil {
			t.Fatal(err)
		}
		credential, err = s.Apply(manager, api.VaultApply{Change: assign, Token: ticket.Token})
		if err != nil {
			t.Fatal(err)
		}
		refs, err := s.References(user)
		if err != nil || len(refs) != int(version) {
			t.Fatal("reference count", err)
		}
		for _, ref := range refs {
			if ref.Version == version {
				previous = ref.VaultUse
			}
		}
		if err := s.Probe(other, previous); !errors.Is(err, access.ErrDenied) {
			t.Fatal("cross-member key access")
		}
		if err := s.WithReference(user, previous, func(value []byte) error {
			signer, err := ssh.ParsePrivateKey(value)
			if err != nil || !bytes.Equal(value, material) || !bytes.Equal(signer.PublicKey().Marshal(), want.Marshal()) {
				return errors.New("SSH key was altered")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		audit, err := h.s.Audit(manager)
		if err != nil {
			t.Fatal(err)
		}
		projection, err := json.Marshal([]any{credential, refs, audit})
		line := bytes.TrimSpace(bytes.SplitN(material, []byte("\n"), 3)[1])
		if err != nil || bytes.Contains(projection, line) || bytes.Contains(projection, []byte("PRIVATE KEY")) {
			t.Fatal("key material in metadata or audit")
		}
	}
}
