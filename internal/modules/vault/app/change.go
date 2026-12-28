package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var target = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

// Exact command shapes prevent unnoticed fields from changing the meaning
// of an operation. Create and rotate values are never part of a preview.
func shape(c api.VaultChange) bool {
	want := api.VaultChange{Action: c.Action, ID: c.ID, Revision: c.Revision}
	if c.Action == "create" {
		return c == (api.VaultChange{Action: "create", Name: c.Name, Purpose: c.Purpose}) &&
			c.Name != "" && strings.TrimSpace(c.Name) == c.Name && utf8.RuneCountInString(c.Name) <= 64 && strings.IndexFunc(c.Name, unicode.IsControl) < 0 &&
			slices.Contains([]string{"connection", "delivery", "model", "integration"}, c.Purpose)
	}
	if c.ID == "" || c.Revision < 1 {
		return false
	}
	switch c.Action {
	case "inspect", "pause", "rotate":
	case "attach":
		if !slices.Contains([]string{"connection", "plan", "job"}, c.Kind) || !target.MatchString(c.Target) || c.MemberID == "" {
			return false
		}
		want.Kind, want.Target, want.MemberID = c.Kind, c.Target, c.MemberID
	case "withdraw":
		if c.ReferenceID == "" {
			return false
		}
		want.ReferenceID = c.ReferenceID
	default:
		return false
	}
	return c == want
}

type checked struct {
	Change         api.VaultChange
	Impact         api.VaultImpact
	MemberRevision int64
	Value          string
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.VaultChange) (checked, error) {
	var cmd checked
	if !shape(c) {
		return cmd, access.ErrInvalid
	}
	cmd.Change = c
	v := &cmd.Impact
	if c.Action == "create" {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM vault_credentials WHERE space_id=? AND name=?", a.Space, c.Name).Scan(&n); err != nil {
			return cmd, err
		}
		if n != 0 {
			return cmd, access.ErrConflict
		}
		v.Credential = api.Credential{Name: c.Name, Purpose: c.Purpose, Version: 1, Revision: 1, State: "active"}
		v.Consumers = []api.VaultReference{}
		v.Versions = []api.VaultVersion{}
		return cmd, nil
	}
	var err error
	v.Credential, err = get(ctx, tx, a.Space, c.ID)
	if err != nil {
		return cmd, err
	}
	if v.Credential.Revision != c.Revision {
		return cmd, access.ErrConflict
	}
	v.Consumers, err = references(ctx, tx, a.Space, c.ID, "", 0, false)
	if err != nil {
		return cmd, err
	}
	v.Versions, err = versions(ctx, tx, a.Space, c.ID)
	if err != nil {
		return cmd, err
	}
	switch c.Action {
	case "pause":
		if v.Credential.State != "active" {
			return cmd, access.ErrConflict
		}
	case "attach":
		if v.Credential.State != "active" {
			return cmd, access.ErrConflict
		}
		users, err := s.Holders(ctx, tx, use)
		if err != nil {
			return cmd, err
		}
		for _, m := range users {
			if m.ID == c.MemberID {
				cmd.MemberRevision = m.Revision
			}
		}
		if cmd.MemberRevision == 0 {
			return cmd, access.ErrDenied
		}
		for _, r := range v.Consumers {
			if r.State == "active" && r.Kind == c.Kind && r.Target == c.Target && r.MemberID == c.MemberID {
				return cmd, access.ErrConflict
			}
		}
	case "withdraw":
		for _, r := range v.Consumers {
			if r.ReferenceID == c.ReferenceID && r.State != "revoked" {
				return cmd, nil
			}
		}
		return cmd, access.ErrDenied
	}
	return cmd, nil
}

func (s *Service) Preview(ctx context.Context, c api.VaultChange) (api.VaultImpact, error) {
	var out api.VaultImpact
	err := s.Run(ctx, "vault.preview", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		cmd, err := s.inspect(ctx, tx, a, c)
		if err != nil {
			return err
		}
		out = cmd.Impact
		return nil
	})
	return out, err
}

func validValue(c api.VaultChange, value string) bool {
	write := c.Action == "create" || c.Action == "rotate"
	return c.Action != "inspect" && write == (value != "") && len(value) <= 16384 && utf8.ValidString(value)
}

func impactOnly(action string) bool {
	return action == "withdraw" || action == "pause"
}

func (s *Service) command(ctx context.Context, tx *sql.Tx, a access.Subject, c api.VaultChange, value string) (checked, error) {
	if !validValue(c, value) {
		return checked{}, access.ErrInvalid
	}
	x, err := s.inspect(ctx, tx, a, c)
	if err != nil {
		return checked{}, err
	}
	x.Value = value
	return x, nil
}

func (s *Service) Review(ctx context.Context, in api.VaultReview) (api.Ticket, error) {
	if !shape(in.Change) || !validValue(in.Change, in.Value) {
		return api.Ticket{}, access.ErrInvalid
	}
	op := "vault." + in.Change.Action
	inspect := func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.command(ctx, tx, a, in.Change, in.Value)
	}
	if impactOnly(in.Change.Action) {
		return s.Acknowledge(ctx, op, manage, inspect)
	}
	if _, err := s.Preview(ctx, in.Change); err != nil {
		return api.Ticket{}, err
	}
	// Rotation and assignment grant future use of a secret. Legacy clients
	// can still request an identity ticket before saving a first version.
	return s.Confirm(ctx, in.Proof, op, manage, inspect)
}

func associated(space string, v api.Credential) []byte {
	data, _ := json.Marshal([]any{KeyPurpose, space, v.ID, v.Purpose, v.Version})
	return data
}

func (s *Service) Apply(ctx context.Context, in api.VaultApply) (api.Credential, error) {
	c := in.Change
	if !shape(c) {
		return api.Credential{}, access.ErrInvalid
	}
	var out api.Credential
	op := "vault." + c.Action
	err := s.Run(ctx, op, manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		cmd, err := s.command(ctx, tx, a, c, in.Value)
		if err != nil {
			return err
		}
		if impactOnly(c.Action) {
			err = s.ConsumeImpact(ctx, tx, in.Token, op, cmd)
		} else if c.Action != "create" || in.Token != "" {
			err = s.Consume(ctx, tx, in.Token, op, cmd)
		}
		if err != nil {
			return err
		}
		v := cmd.Impact.Credential
		now := s.Bus.Now().UnixMilli()
		if c.Action == "create" {
			v.ID = rand.Text()
			_, err = tx.ExecContext(ctx, `INSERT INTO vault_credentials(space_id,id,name,purpose,state,version,revision) VALUES(?,?,?,?,?,?,?)`, a.Space, v.ID, v.Name, v.Purpose, v.State, v.Version, v.Revision)
		} else {
			v.Revision++
			switch c.Action {
			case "pause":
				v.State = "paused"
			case "rotate":
				v.Version++
				v.State = "active"
			case "attach":
				_, err = tx.ExecContext(ctx, `INSERT INTO vault_references(space_id,id,credential_id,version,kind,target,member_id,member_revision) VALUES(?,?,?,?,?,?,?,?)`, a.Space, rand.Text(), v.ID, v.Version, c.Kind, c.Target, c.MemberID, cmd.MemberRevision)
			case "withdraw":
				_, err = tx.ExecContext(ctx, "UPDATE vault_references SET revoked_at=? WHERE space_id=? AND id=? AND credential_id=?", now, a.Space, c.ReferenceID, v.ID)
			}
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `UPDATE vault_credentials SET state=?,version=?,revision=? WHERE space_id=? AND id=?`, v.State, v.Version, v.Revision, a.Space, v.ID)
		}
		if err != nil {
			return err
		}
		if c.Action == "create" || c.Action == "rotate" {
			plain := []byte(in.Value)
			defer clear(plain)
			sealed := s.box.Seal(nil, nil, plain, associated(a.Space, v))
			if _, err := tx.ExecContext(ctx, `INSERT INTO vault_versions(space_id,credential_id,version,ciphertext,created_at) VALUES(?,?,?,?,?)`, a.Space, v.ID, v.Version, sealed, now); err != nil {
				return err
			}
		}
		out = v
		return s.Audit(ctx, tx, a, op, v.ID)
	})
	if err != nil {
		return api.Credential{}, err
	}
	return out, nil
}
