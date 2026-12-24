// Package app owns client registration, delegation and credential lifecycle.
package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/clients/domain"
	"github.com/Yui100901/matrestra/internal/modules/scenes/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

type Scenes interface {
	AppPreflight(context.Context, *sql.Tx, api.OperationRef) context.Context
	Exposure(context.Context, *sql.Tx, access.Subject, contract.Selection) (contract.Exposure, error)
	InvokeApp(context.Context, *sql.Tx, contract.Client, api.SceneInvoke) (api.SceneInvocation, bool, error)
	AppResult(context.Context, *sql.Tx, contract.Client, string) (api.SceneInvocation, error)
}

type Service struct {
	access.Runtime
	Scenes Scenes
	Observations
}

type grant struct {
	Issuer access.Subject
	Scope  api.ClientScope
	Stamp  string
}

type record struct {
	grant
	ID, AppID                  string
	CreatedAt, RevokedAt, Used int64
}

func (g record) view(now int64) api.ClientGrant {
	v := api.ClientGrant{ID: g.ID, AppID: g.AppID, Issuer: g.Issuer.Member, Scope: g.Scope, CreatedAt: g.CreatedAt, RevokedAt: g.RevokedAt, Used: g.Used, State: "active"}
	switch {
	case g.RevokedAt > 0:
		v.State = "revoked"
	case now >= g.Scope.ExpiresAt:
		v.State = "expired"
	case now < g.Scope.StartsAt:
		v.State = "scheduled"
	}
	return v
}

func exposed(err error) error {
	if errors.Is(err, work.ErrUnavailable) || errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	return err
}

func selection(g api.ClientScope) contract.Selection {
	x := contract.Selection{Instance: g.InstanceID, Project: g.ProjectID, Revision: g.BindingRevision}
	for _, o := range g.Operations {
		x.Operations = append(x.Operations, api.OperationRef{InstanceID: g.InstanceID, Key: o.Key, Version: o.Version})
	}
	for _, p := range g.Properties {
		x.Fields = append(x.Fields, contract.Field{Role: p.Role, Name: p.Field})
	}
	for _, e := range g.Events {
		x.Fields = append(x.Fields, contract.Field{Role: e.Role, Name: e.Field, Subscribe: true})
	}
	return x
}

// The stamp includes the delegator and recipient independently, as well as
// module generations, exact role bindings and the current instance revision.
func (s *Service) rights(ctx context.Context, tx *sql.Tx, a access.Subject, app api.ClientApp, g api.ClientScope) (contract.Exposure, string, error) {
	var out contract.Exposure
	if !app.Enabled || !domain.Scope(g) {
		return out, "", access.ErrInvalid
	}
	kind := "person"
	if app.Registration.Kind == "machine" {
		if app.Registration.MachineID != g.MemberID || !app.HasKey {
			return out, "", access.ErrDenied
		}
		kind = "application"
	}
	issuer, err := s.GrantStamp(ctx, tx, a, access.ObjectCheck{Point: "clients.grant"})
	if err != nil {
		return out, "", err
	}
	x, err := s.Scenes.Exposure(ctx, tx, a, selection(g))
	if err != nil {
		return out, "", err
	}
	if len(x.Operations) != len(g.Operations) {
		return out, "", access.ErrDenied
	}
	for i, o := range x.Operations {
		if !domain.Operation(g.Operations[i], o) {
			return out, "", access.ErrInvalid
		}
	}
	subject, err := s.ObjectStamp(ctx, tx, a.Space, g.MemberID, kind, x.Required...)
	if err != nil {
		return out, "", err
	}
	raw, err := json.Marshal([]any{"client-rights-v1", a.Space, app.ID, g, issuer, x.Stamp, subject})
	if err != nil {
		return out, "", err
	}
	digest := sha256.Sum256(raw)
	return x, hex.EncodeToString(digest[:]), nil
}

func (s *Service) live(ctx context.Context, tx *sql.Tx, app api.ClientApp, r record) (contract.Exposure, error) {
	var empty contract.Exposure
	if app.ID != r.AppID || !app.Enabled || r.view(s.Bus.Now().UnixMilli()).State != "active" {
		return empty, access.ErrDenied
	}
	x, stamp, err := s.rights(ctx, tx, r.Issuer, app, r.Scope)
	if err != nil {
		return empty, exposed(err)
	}
	if stamp != r.Stamp {
		return empty, access.ErrDenied
	}
	return x, nil
}
