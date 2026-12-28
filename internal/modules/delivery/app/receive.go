package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"time"
)

type Push struct {
	ID, Delivery, Event, Signature string
	Body                           []byte
}

var dispatch = work.Spec{Module: "delivery", Kind: "dispatch", Recovery: work.Retry}

func (s *Service) reply(ctx context.Context, h hook, id, tracking, kind string) api.HookReply {
	out := api.HookReply{Tracking: tracking, Decision: kind}
	if h.Config.ID == "" {
		return out
	}
	if !domain.DeliveryID(id) {
		id = ""
	}
	a := h.Sources.Actor
	bounded, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = s.Bus.DB.Write(bounded, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.RequireSpace(ctx, tx, a.Space); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO delivery_replies(space_id,project_id,alias,delivery,at,decision,tracking) VALUES(?,?,?,?,?,?,?)", a.Space, h.Config.ProjectID, h.Config.Alias, id, s.Bus.Now().UnixMilli(), kind, tracking)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM delivery_replies WHERE space_id=? AND project_id=? AND seq<=
 (SELECT seq FROM delivery_replies WHERE space_id=? AND project_id=? ORDER BY seq DESC LIMIT 1 OFFSET 1000)`, a.Space, h.Config.ProjectID, a.Space, h.Config.ProjectID)
		return err
	})
	return out
}

func aliasDelivery(ctx context.Context, tx *sql.Tx, h hook, id, digest, tracking string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO delivery_aliases(space_id,project_id,alias,delivery,digest,tracking) VALUES(?,?,?,?,?,?)", h.Sources.Actor.Space, h.Config.ProjectID, h.Config.Alias, id, digest, tracking)
	return err
}

// Deduplicate both a retried delivery and a newly assigned delivery UUID for
// the identical signed event. Conflicting reuse never changes the first run.
func duplicate(ctx context.Context, tx *sql.Tx, h hook, id, digest string) (string, error) {
	var old, tracking string
	err := tx.QueryRowContext(ctx, "SELECT digest,tracking FROM delivery_aliases WHERE space_id=? AND project_id=? AND alias=? AND delivery=?", h.Sources.Actor.Space, h.Config.ProjectID, h.Config.Alias, id).Scan(&old, &tracking)
	if err == nil {
		if old != digest {
			return "", access.ErrConflict
		}
		return tracking, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if h.Config.Method != "hook" {
		return "", nil
	}
	err = tx.QueryRowContext(ctx, "SELECT tracking FROM delivery_receipts WHERE hook_id=? AND digest=? AND method='hook' LIMIT 1", h.Config.ID, digest).Scan(&tracking)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return tracking, aliasDelivery(ctx, tx, h, id, digest, tracking)
}

func (s *Service) queue(ctx context.Context, tx *sql.Tx, h hook, b bundle, v api.RepoReceipt, digest string) (api.RepoReceipt, error) {
	if err := s.liveHook(ctx, tx, h); err != nil {
		return v, err
	}
	prior, err := duplicate(ctx, tx, h, v.Delivery, digest)
	if err != nil {
		return v, err
	}
	if prior != "" {
		v.Decision, v.Tracking = "duplicate", prior
		return v, nil
	}
	if v.Commit == "" || pin(b, v.Alias) != v.Commit {
		return v, access.ErrConflict
	}
	// A tag creation and a push notification can describe the same release
	// with different delivery IDs and payloads. Coalesce them while holding
	// the write transaction, but keep distinct tags at the same commit.
	if v.Tag != "" {
		var previous, commit string
		err = tx.QueryRowContext(ctx, `SELECT tracking,commit_id FROM delivery_receipts
 WHERE hook_id=? AND revision=? AND tag_name=? AND tag_name<>'' ORDER BY rowid DESC LIMIT 1`,
			h.Config.ID, h.Config.Revision, v.Tag).Scan(&previous, &commit)
		if err == nil && commit == v.Commit {
			v.Decision, v.Tracking = "duplicate", previous
			return v, aliasDelivery(ctx, tx, h, v.Delivery, digest, previous)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return v, err
		}
	}
	if err = s.store(ctx, tx, b); err != nil {
		return v, err
	}
	a := h.Sources.Actor
	t := a.Trace(v.Tracking)
	t.Cause = v.Tracking
	job, err := s.Bus.Enqueue(ctx, tx, t, dispatch, s.Bus.Now())
	if err != nil {
		return v, err
	}
	v.Decision, v.Result, v.LockID = "accepted", "queued", b.Meta.ID
	_, err = tx.ExecContext(ctx, `INSERT INTO delivery_receipts(tracking,space_id,project_id,alias,hook_id,revision,method,delivery,digest,at,decision,result,commit_id,lock_id,job,run_id,tag_name)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'',?)`, v.Tracking, a.Space, h.Config.ProjectID, v.Alias, h.Config.ID, h.Config.Revision, v.Method, v.Delivery, digest, v.At, v.Decision, v.Result, v.Commit, v.LockID, job, v.Tag)
	if err != nil {
		return v, err
	}
	if err = aliasDelivery(ctx, tx, h, v.Delivery, digest, v.Tracking); err != nil {
		return v, err
	}
	return v, s.Bus.Audit(ctx, tx, t, "delivery.accepted", "ok")
}

// Receive has no browser session. The URL chooses a previously reviewed
// binding, never the space, repository URL, actor, credential or rule.
func (s *Service) Receive(ctx context.Context, in Push) api.HookReply {
	var h hook
	track := rand.Text()
	reject := func(reason string) api.HookReply { return s.reply(ctx, h, in.Delivery, track, reason) }
	if !domain.DeliveryID(in.Delivery) || !domain.DeliveryID(in.ID) || len(in.Body) == 0 || len(in.Body) > 1<<20 {
		return reject("payload")
	}
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
			return err
		}
		var err error
		h, err = loadHook(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		return s.Bus.RequireSpace(ctx, tx, h.Sources.Actor.Space)
	})
	if err != nil || h.Config.Method != "hook" {
		return reject("unavailable")
	}
	if !h.Config.Enabled {
		return reject("paused")
	}
	valid := false
	err = s.Vault.WithConsumer(ctx, h.Sources.Actor, h.Config.CredentialID, h.Use, func(ctx context.Context, tx *sql.Tx) error { return s.liveHook(ctx, tx, h) }, func(secret []byte) error {
		valid = domain.Verify(in.Body, secret, in.Signature)
		return nil
	})
	if err != nil {
		return reject("inactive")
	}
	if !valid {
		return reject("signature")
	}
	if in.Event != "push" && in.Event != "create" {
		return reject("event")
	}
	digest := gitstore.Digest(in.Body)
	var prior string
	var registry gitstore.Registry
	err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if err := s.liveHook(ctx, tx, h); err != nil {
			return err
		}
		var err error
		registry, err = s.registry(ctx, tx, h.Sources.Actor.Space, h.Sources.Set.ProjectID)
		if err != nil {
			return err
		}
		prior, err = duplicate(ctx, tx, h, in.Delivery, digest)
		return err
	})
	if errors.Is(err, access.ErrConflict) {
		return reject("conflict")
	}
	if err != nil {
		return reject("inactive")
	}
	if prior != "" {
		return api.HookReply{Tracking: prior, Decision: "duplicate"}
	}
	spec := h.spec()
	src, ok := registry.Lookup(h.Sources.Actor.Space, spec.Origin)
	if !ok {
		return reject("repository")
	}
	event, reason := domain.Push(in.Body, src.ID, src.Repository, spec, in.Event, h.Config.TagPattern)
	if reason != "" {
		return reject(reason)
	}
	b, err := s.collect(ctx, h.Sources, &event)
	if err != nil {
		return reject("checkout")
	}
	v := api.RepoReceipt{Delivery: in.Delivery, At: s.Bus.Now().UnixMilli(), Tracking: track, Alias: spec.Alias, Tag: event.Tag, Commit: pin(b, spec.Alias), Method: "hook"}
	err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		v, err = s.queue(ctx, tx, h, b, v, digest)
		return err
	})
	if err != nil || v.LockID != b.Meta.ID {
		_ = b.key().Remove(s.Bus.DB)
	}
	if errors.Is(err, access.ErrConflict) {
		return reject("conflict")
	}
	if err != nil {
		return reject("queue")
	}
	return api.HookReply{Tracking: v.Tracking, Decision: v.Decision}
}
