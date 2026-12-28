package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Graphs interface {
	ArtifactBuild(context.Context, *sql.Tx, access.Subject, string, string) (api.ArtifactBuild, error)
	LinkedAttempt(context.Context, *sql.Tx, access.Subject, string, string, string) (api.GraphRef, error)
	CheckProjectScope(context.Context, *sql.Tx, string, string, string) error
	Evidence(context.Context, *sql.Tx, access.Subject, contract.Comparison) (contract.Observation, error)
	Quiescent(context.Context, *sql.Tx, access.Subject, api.GraphRef, bool) error
	GuardArtifact(context.Context, *sql.Tx, contract.Task, string) error
	ArtifactReferenced(context.Context, *sql.Tx, string, string, string) (bool, error)
	GuardTask(context.Context, *sql.Tx, contract.Task) error
	CheckWebhook(context.Context, *sql.Tx, access.Subject, contract.Signal) error
	Webhook(context.Context, *sql.Tx, contract.Signal) (api.RuleOutcome, error)
	RunStatus(context.Context, *sql.Tx, access.Subject, string) (string, error)
}
type hook struct {
	Config  api.RepoTrigger
	Sources sourceContext
	Use     api.VaultUse
	Last    string
}

func (h hook) spec() api.RepoSpec {
	for _, v := range h.Sources.Set.Items {
		if v.Alias == h.Config.Alias {
			return v
		}
	}
	return api.RepoSpec{}
}
func (h hook) signal(id, lock string, at int64) contract.Signal {
	v := h.Config
	sig := contract.Signal{Space: h.Sources.Actor.Space, Rule: v.Rule, ID: id, At: at, Issuer: "git." + v.ProjectID + "." + v.Alias}
	if v.Input != "" {
		sig.Inputs = []api.GraphValue{{Name: v.Input, Value: lock}}
	}
	return sig
}
func loadHook(ctx context.Context, tx *sql.Tx, id string) (hook, error) {
	var h hook
	var raw []byte
	var last string
	err := tx.QueryRowContext(ctx, "SELECT snapshot,last_sha FROM delivery_hooks WHERE id=?", id).Scan(&raw, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return h, access.ErrDenied
	}
	if err != nil {
		return h, err
	}
	if err = json.Unmarshal(raw, &h); err != nil {
		return h, err
	}
	if h.Config.ID != id || h.Sources.Set.ProjectID != h.Config.ProjectID {
		return hook{}, access.ErrDenied
	}
	h.Last = last
	return h, nil
}

func (s *Service) ready(ctx context.Context, tx *sql.Tx, h hook) error {
	v := h.Config
	a := h.Sources.Actor
	if !v.Enabled || s.Graph == nil {
		return access.ErrDenied
	}
	if err := s.Background(ctx, tx, a, "delivery.trigger", projects.Scope(v.ProjectID)); err != nil {
		return err
	}
	if v.TagPattern != "" {
		if v.Method != "hook" || !domain.ValidTagPattern(v.TagPattern) {
			return access.ErrInvalid
		}
		if err := s.Background(ctx, tx, a, "delivery.sources", projects.Scope(v.ProjectID)); err != nil {
			return err
		}
	}
	if err := s.check(ctx, tx, h.Sources); err != nil {
		return err
	}
	if v.Method == "hook" {
		if _, err := s.Vault.Resolve(ctx, tx, a, v.CredentialID, h.Use); err != nil {
			return err
		}
	}
	return s.Graph.CheckWebhook(ctx, tx, a, h.signal("check", "AAAAAAAAAAAAAAAAAAAAAAAAAA", s.Bus.Now().UnixMilli()))
}
func (s *Service) liveHook(ctx context.Context, tx *sql.Tx, h hook) error {
	current, err := loadHook(ctx, tx, h.Config.ID)
	if err != nil {
		return err
	}
	if current.Config != h.Config || current.Sources.Actor != h.Sources.Actor {
		return access.ErrConflict
	}
	return s.ready(ctx, tx, current)
}

type hookUpdate struct {
	Binding        hook
	Before         api.RepoTrigger
	PreviousMember string
}

func (s *Service) hookChange(ctx context.Context, tx *sql.Tx, a access.Subject, v api.RepoTrigger) (hookUpdate, error) {
	u := hookUpdate{Binding: hook{Config: v}}
	h := &u.Binding
	if _, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.trigger"); err != nil {
		return u, err
	}
	if v.ID != "" {
		old, err := loadHook(ctx, tx, v.ID)
		if err != nil {
			return u, err
		}
		if old.Sources.Actor.Space != a.Space || old.Config.ProjectID != v.ProjectID || old.Config.Alias != v.Alias || old.Config.Method != v.Method {
			return u, access.ErrDenied
		}
		if old.Config.Revision != v.Revision {
			return u, access.ErrConflict
		}
		u.Before, u.PreviousMember = old.Config, old.Sources.Actor.Member
		if old.Config.Enabled && !v.Enabled {
			// Stopping remains possible even if the credential, rule or source
			// is no longer available. A stop cannot silently edit the binding.
			old.Config.Enabled = false
			if old.Config != v {
				return u, access.ErrInvalid
			}
			u.Binding = old
			return u, nil
		}
	} else if v.Revision != 0 {
		return u, access.ErrInvalid
	}
	if !domain.Alias(v.Alias) || len(v.Input) > 64 || v.BuildOnFirstObservation && v.Method != "poll" ||
		v.TagPattern != "" && (v.Method != "hook" || !domain.ValidTagPattern(v.TagPattern)) {
		return u, access.ErrInvalid
	}
	if v.TagPattern != "" {
		if _, err := s.authorize(ctx, tx, a, v.ProjectID, "delivery.sources"); err != nil {
			return u, err
		}
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM delivery_hooks WHERE space_id=? AND project_id=? AND alias=? AND method=? AND id<>?", a.Space, v.ProjectID, v.Alias, v.Method, v.ID).Scan(&n); err != nil {
		return u, err
	}
	if n > 0 {
		return u, access.ErrConflict
	}
	set, _, err := sources(ctx, tx, a.Space, v.ProjectID)
	if err != nil {
		return u, err
	}
	h.Sources, err = s.admit(ctx, tx, a, api.RepoRef{ProjectID: v.ProjectID, Revision: set.Revision})
	if err != nil {
		return u, err
	}
	spec := h.spec()
	if spec.Alias == "" || spec.Kind == "sha" {
		return u, access.ErrInvalid
	}
	switch v.Method {
	case "hook":
		registry, err := s.registry(ctx, tx, a.Space, v.ProjectID)
		if err != nil {
			return u, err
		}
		origin, ok := registry.Lookup(a.Space, spec.Origin)
		if !ok || origin.ID < 1 || v.Seconds != 0 {
			return u, access.ErrInvalid
		}
		if v.CredentialID == "" {
			if v.Enabled || v.Version != 0 {
				return u, access.ErrInvalid
			}
		} else {
			if v.Version < 1 {
				return u, access.ErrInvalid
			}
			h.Use, err = s.Vault.Resolve(ctx, tx, a, v.CredentialID, api.VaultUse{Purpose: "integration", Kind: "job", Target: "hook." + v.ProjectID + "." + v.Alias, Version: v.Version})
			if err != nil {
				return u, err
			}
		}
	case "poll":
		if v.Seconds < 30 || v.Seconds > 86400 || v.CredentialID != "" || v.Version != 0 {
			return u, access.ErrInvalid
		}
	default:
		return u, access.ErrInvalid
	}
	// The optional fields may be left blank in a draft. If supplied, they
	// must still resolve for this member, issuer, rule and exact revision.
	if !v.Enabled && v.Rule == (api.RuleRef{}) && v.Input == "" {
		return u, nil
	}
	if v.Rule.ID == "" || v.Rule.Revision < 1 || s.Graph == nil {
		return u, access.ErrInvalid
	}
	if !v.Enabled {
		return u, s.Graph.CheckWebhook(ctx, tx, a, h.signal("check", "AAAAAAAAAAAAAAAAAAAAAAAAAA", s.Bus.Now().UnixMilli()))
	}
	return u, s.ready(ctx, tx, *h)
}

func (s *Service) inspectHook(ctx context.Context, tx *sql.Tx, a access.Subject, c api.RepoHookCommand) (hookUpdate, error) {
	switch c.Action {
	case "":
		return s.hookChange(ctx, tx, a, c.Trigger)
	case "poll":
		h, err := s.inspectPoll(ctx, tx, a, api.RepoHookRef{ID: c.Trigger.ID, Revision: c.Trigger.Revision})
		if err != nil {
			return hookUpdate{}, err
		}
		if h.Config != c.Trigger {
			return hookUpdate{}, access.ErrConflict
		}
		return hookUpdate{Binding: h}, nil
	default:
		return hookUpdate{}, access.ErrInvalid
	}
}

func (s *Service) previewHook(ctx context.Context, c api.RepoHookCommand) (hookUpdate, error) {
	var plan hookUpdate
	err := s.Run(ctx, "delivery.trigger_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		plan, err = s.inspectHook(ctx, tx, a, c)
		return err
	})
	return plan, err
}

func (s *Service) PreviewHook(ctx context.Context, c api.RepoHookCommand) (api.RepoHookImpact, error) {
	plan, err := s.previewHook(ctx, c)
	if err != nil {
		return api.RepoHookImpact{}, err
	}
	h := plan.Binding
	spec := h.spec()
	return api.RepoHookImpact{Member: h.Sources.Actor.Member, PreviousMember: plan.PreviousMember, SourceRevision: h.Sources.Set.Revision,
		Origin: spec.Origin, Kind: spec.Kind, Ref: spec.Ref, Last: h.Last}, nil
}

func (s *Service) HookReview(ctx context.Context, in api.RepoHookReview) (api.Ticket, error) {
	c := api.RepoHookCommand{Action: in.Action, Trigger: in.Trigger}
	if c.Action == "poll" {
		return s.Acknowledge(ctx, "delivery.poll", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
			u, err := s.inspectHook(ctx, tx, a, c)
			return u.Binding, err
		})
	}
	if !c.Trigger.Enabled {
		return s.Acknowledge(ctx, "delivery.trigger", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
			return s.inspectHook(ctx, tx, a, c)
		})
	}
	// Enabling an unattended trigger delegates future runs to the event
	// source. Resolve the source, credential and graph before checking MFA.
	plan, err := s.previewHook(ctx, c)
	if err != nil {
		return api.Ticket{}, err
	}
	return s.Confirm(ctx, in.Proof, "delivery.trigger", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		live, err := s.inspectHook(ctx, tx, a, c)
		if err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(live, plan) {
			return nil, access.ErrConflict
		}
		return live, nil
	})
}

func (s *Service) HookApply(ctx context.Context, in api.RepoHookApply) (api.RepoTrigger, error) {
	var v api.RepoTrigger
	err := s.Run(ctx, "delivery.trigger", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		u, err := s.hookChange(ctx, tx, a, in.Trigger)
		if err != nil {
			return err
		}
		h := u.Binding
		switch {
		case h.Config.Enabled:
			err = s.Consume(ctx, tx, in.Token, "delivery.trigger", u)
		case u.Before.Enabled || in.Token != "":
			err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.trigger", u)
		}
		if err != nil {
			return err
		}
		v = h.Config
		if v.ID == "" {
			v.ID = rand.Text()
		}
		v.Revision++
		h.Config = v
		var next int64
		if v.Method == "poll" && v.Enabled {
			next = s.Bus.Now().Add(time.Duration(v.Seconds) * time.Second).UnixMilli()
		}
		h.Last = ""
		raw, err := json.Marshal(h)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_hooks(id,space_id,project_id,alias,method,revision,snapshot,next_at,last_sha)
 VALUES(?,?,?,?,?,?,?,?,'') ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,snapshot=excluded.snapshot,next_at=excluded.next_at,last_sha=''`, v.ID, a.Space, v.ProjectID, v.Alias, v.Method, v.Revision, raw, next)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.trigger", v.ID)
	})
	if err != nil {
		return api.RepoTrigger{}, err
	}
	return v, nil
}

func (s *Service) Hooks(ctx context.Context, in api.RepoLookup) (api.RepoHooks, error) {
	out := api.RepoHooks{Triggers: []api.RepoTrigger{}, Receipts: []api.RepoReceipt{}}
	err := s.Run(ctx, "delivery.hooks", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, ""); err != nil {
			return err
		}
		if len(in.Delivery) > 128 {
			return access.ErrInvalid
		}
		out.CanManage = s.Demand(ctx, tx, "delivery.trigger", projects.Scope(in.ProjectID)) == nil
		rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM delivery_hooks WHERE space_id=? AND project_id=? ORDER BY alias,method", a.Space, in.ProjectID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var h hook
			if err = rows.Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &h); err != nil {
				return err
			}
			if !out.CanManage {
				h.Config.CredentialID = ""
			}
			out.Triggers = append(out.Triggers, h.Config)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		rows, err = tx.QueryContext(ctx, `SELECT tracking,delivery,alias,at,method,decision,result,commit_id,lock_id,run_id,tag_name FROM delivery_receipts
 WHERE space_id=? AND project_id=? AND (?='' OR delivery=? OR tracking=? OR tracking IN (SELECT tracking FROM delivery_aliases WHERE space_id=? AND project_id=? AND delivery=?))
 UNION ALL SELECT tracking,delivery,alias,at,'hook',decision,'','','','','' FROM delivery_replies
 WHERE space_id=? AND project_id=? AND (?='' OR delivery=? OR tracking=?)
 ORDER BY at DESC LIMIT 100`, a.Space, in.ProjectID, in.Delivery, in.Delivery, in.Delivery, a.Space, in.ProjectID, in.Delivery, a.Space, in.ProjectID, in.Delivery, in.Delivery, in.Delivery)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v api.RepoReceipt
			if err = rows.Scan(&v.Tracking, &v.Delivery, &v.Alias, &v.At, &v.Method, &v.Decision, &v.Result, &v.Commit, &v.LockID, &v.RunID, &v.Tag); err != nil {
				return err
			}
			if v.RunID != "" {
				status, err := s.Graph.RunStatus(ctx, tx, a, v.RunID)
				if err == nil {
					v.Result = status
				} else {
					v.Result = "restricted"
					v.RunID = ""
				}
			}
			out.Receipts = append(out.Receipts, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.RepoHooks{}, err
	}
	return out, nil
}

func pin(b bundle, alias string) string {
	n := slices.IndexFunc(b.Meta.Pins, func(v api.RepoPin) bool { return v.Alias == alias })
	if n < 0 {
		return ""
	}
	return b.Meta.Pins[n].Commit
}
