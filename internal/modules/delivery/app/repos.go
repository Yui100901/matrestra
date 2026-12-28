// Package app owns project delivery snapshots. Network and Git operations
// run outside SQL transactions and are revalidated before accepting a result.
package app

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/blob"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type Vault interface {
	Resolve(context.Context, *sql.Tx, access.Subject, string, api.VaultUse) (api.VaultUse, error)
	WithConsumer(context.Context, access.Subject, string, api.VaultUse, func(context.Context, *sql.Tx) error, func([]byte) error) error
}
type Service struct {
	NotifyProtection func(context.Context, *sql.Tx, string, string, string, string) error
	environmentFiles cipher.AEAD
	ResolveSet       func(context.Context, *sql.Tx, access.Subject, string, string, int64) ([]api.Setting, error)
	Versions         VersionRuntime
	CheckEnvironment func(context.Context, *sql.Tx, string, string, string) error
	Machines
	Graph Graphs
	access.Runtime
	Vault          Vault
	Origins        gitstore.Registry
	GitSSH         *gitstore.SSHTransport
	Project        func(context.Context, *sql.Tx, string, string) (api.Project, error)
	ResolveSetting func(context.Context, *sql.Tx, access.Subject, api.SettingRef) (api.Setting, error)
	Variables      func(context.Context, *sql.Tx, access.Subject, api.SettingScope) ([]api.Setting, error)
}
type sourceContext struct {
	Choices         []api.RepoChoice `json:"Choices,omitempty"`
	Actor           access.Subject
	ProjectRevision int64
	Set             api.RepoSet
	Sources         string
	Uses            []api.VaultUse
}
type bundle struct {
	Meta    api.RepoLock
	Context sourceContext
	Content []byte
}

func (s *Service) authorize(ctx context.Context, tx *sql.Tx, a access.Subject, project, point string) (api.Project, error) {
	var p api.Project
	if err := s.Bus.Require(ctx, tx, "delivery"); err != nil {
		return p, access.ErrDenied
	}
	for _, permission := range []string{"projects.read", "delivery.read", point} {
		if permission != "" {
			if err := s.Background(ctx, tx, a, permission, contract.Scope(project)); err != nil {
				return p, err
			}
		}
	}
	return s.Project(ctx, tx, a.Space, project)
}
func sources(ctx context.Context, tx *sql.Tx, space, id string) (api.RepoSet, string, error) {
	v := api.RepoSet{ProjectID: id, Items: []api.RepoSpec{}}
	var raw []byte
	var stamp string
	err := tx.QueryRowContext(ctx, "SELECT definition,sources FROM delivery_sources WHERE space_id=? AND project_id=?", space, id).Scan(&raw, &stamp)
	if errors.Is(err, sql.ErrNoRows) {
		return v, "", nil
	}
	if err != nil {
		return v, "", err
	}
	err = json.Unmarshal(raw, &v)
	if v.ProjectID != id {
		return v, "", access.ErrDenied
	}
	return v, stamp, err
}
func (s *Service) Repositories(ctx context.Context, in api.ProjectRef) (api.RepoPage, error) {
	out := api.RepoPage{Locks: []api.RepoLock{}}
	err := s.Run(ctx, "delivery.repositories", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ID, ""); err != nil {
			return err
		}
		var err error
		out.Set, _, err = sources(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		registry, err := s.registry(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		out.Origins = registry.Options(a.Space)
		sc := contract.Scope(in.ID)
		out.CanCheckout = s.Demand(ctx, tx, "delivery.checkout", sc) == nil
		out.CanManage = s.Demand(ctx, tx, "delivery.sources", sc) == nil
		rows, err := tx.QueryContext(ctx, "SELECT metadata FROM delivery_locks WHERE space_id=? AND project_id=? ORDER BY created_at DESC,id LIMIT 50", a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			var m api.RepoLock
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &m); err != nil {
				return err
			}
			out.Locks = append(out.Locks, m)
		}
		return rows.Err()
	})
	if err != nil {
		return api.RepoPage{}, err
	}
	return out, nil
}

func (s *Service) resolve(ctx context.Context, tx *sql.Tx, a access.Subject, d api.RepoSet, permission string) (sourceContext, error) {
	f := sourceContext{Actor: a, Set: d, Uses: []api.VaultUse{}}
	p, err := s.authorize(ctx, tx, a, d.ProjectID, permission)
	if err != nil {
		return f, err
	}
	f.ProjectRevision = p.Revision
	if !domain.ValidSet(d) {
		return f, access.ErrInvalid
	}
	registry, err := s.registry(ctx, tx, a.Space, d.ProjectID)
	if err != nil {
		return f, err
	}
	f.Sources, err = registry.Version(a.Space, d)
	if err != nil {
		return f, access.ErrDenied
	}
	for _, v := range d.Items {
		var use api.VaultUse
		if v.CredentialID != "" {
			use, err = s.Vault.Resolve(ctx, tx, a, v.CredentialID, api.VaultUse{Purpose: "delivery", Kind: "job", Target: "git." + v.Origin, Version: v.Version})
			if err != nil {
				return f, err
			}
		}
		f.Uses = append(f.Uses, use)
	}
	return f, nil
}

type sourceChange struct {
	sourceContext
	Before api.RepoSet
	Impact api.RepoImpact
}

// A source change advances the whole set. Even adding one repository
// invalidates every checkout and active trigger fixed to this revision.
func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, v api.RepoSet) (sourceChange, error) {
	var c sourceChange
	var err error
	c.sourceContext, err = s.resolve(ctx, tx, a, v, "delivery.sources")
	if err != nil {
		return c, err
	}
	old, stamp, err := sources(ctx, tx, a.Space, v.ProjectID)
	if err != nil {
		return c, err
	}
	if old.Revision != v.Revision {
		return c, access.ErrConflict
	}
	c.Before = old
	c.Impact.Bindings = []api.RepoConsumer{}
	c.Impact.RecentLocks = []string{}
	if v.Revision == 0 {
		if len(v.Items) == 0 {
			return c, access.ErrInvalid
		}
		return c, nil
	}
	// Ignore only the wire difference between an absent and empty list
	// of submodules. An addition must preserve the other definitions.
	preserved := 0
	for _, next := range v.Items {
		if preserved == len(old.Items) {
			break
		}
		prior := old.Items[preserved]
		if len(next.Submodules) == 0 && len(prior.Submodules) == 0 {
			next.Submodules = prior.Submodules
		}
		if reflect.DeepEqual(prior, next) {
			preserved++
		}
	}
	// Reusing an alias after an administrator replaced its origin is a
	// source change even if the submitted definitions only add a repository.
	registry, err := s.registry(ctx, tx, a.Space, v.ProjectID)
	if err != nil {
		return c, err
	}
	current, lookupErr := registry.Version(a.Space, old)
	c.Impact.OriginsChanged = lookupErr != nil || current != stamp
	c.Impact.RequiresConfirmation = c.Impact.OriginsChanged || len(v.Items) <= len(old.Items) || preserved != len(old.Items)
	locks, err := tx.QueryContext(ctx, `SELECT id,COUNT(*) OVER () FROM delivery_locks
 WHERE space_id=? AND project_id=? AND json_extract(CAST(metadata AS TEXT),'$.revision')=?
 ORDER BY created_at DESC,id LIMIT 50`, a.Space, v.ProjectID, v.Revision)
	if err != nil {
		return c, err
	}
	defer locks.Close()
	for locks.Next() {
		var id string
		if err = locks.Scan(&id, &c.Impact.Locks); err != nil {
			return c, err
		}
		c.Impact.RecentLocks = append(c.Impact.RecentLocks, id)
	}
	if err = locks.Err(); err != nil {
		return c, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,revision,alias,method FROM delivery_hooks
 WHERE space_id=? AND project_id=? AND json_extract(CAST(snapshot AS TEXT),'$.Sources.Set.revision')=?
 AND json_extract(CAST(snapshot AS TEXT),'$.Config.enabled')=1 ORDER BY alias,method`, a.Space, v.ProjectID, v.Revision)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var binding api.RepoConsumer
		if err = rows.Scan(&binding.ID, &binding.Revision, &binding.Alias, &binding.Method); err != nil {
			return c, err
		}
		c.Impact.Bindings = append(c.Impact.Bindings, binding)
	}
	c.Impact.RequiresConfirmation = c.Impact.RequiresConfirmation || c.Impact.Locks > 0 || len(c.Impact.Bindings) > 0
	return c, rows.Err()
}

func (s *Service) PreviewSources(ctx context.Context, in api.RepoSet) (api.RepoImpact, error) {
	var out api.RepoImpact
	err := s.Run(ctx, "delivery.sources_preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c, err := s.inspect(ctx, tx, a, in)
		if err != nil {
			return err
		}
		out = c.Impact
		return nil
	})
	return out, err
}

func (s *Service) Review(ctx context.Context, in api.RepoReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.sources", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspect(ctx, tx, a, in.Set)
	})
}
func (s *Service) Apply(ctx context.Context, in api.RepoApply) (api.RepoSet, error) {
	var out api.RepoSet
	err := s.Run(ctx, "delivery.sources", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		f, err := s.inspect(ctx, tx, a, in.Set)
		if err != nil {
			return err
		}
		if f.Impact.RequiresConfirmation || in.Token != "" {
			if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.sources", f); err != nil {
				return err
			}
		}
		out = f.Set
		out.Items = slices.Clone(out.Items)
		out.Revision++
		if out.Items == nil {
			out.Items = []api.RepoSpec{}
		}
		for i := range out.Items {
			if out.Items[i].Submodules == nil {
				out.Items[i].Submodules = []api.RepoModule{}
			}
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO delivery_sources(space_id,project_id,revision,definition,sources) VALUES(?,?,?,?,?) ON CONFLICT(space_id,project_id)
 DO UPDATE SET revision=excluded.revision,definition=excluded.definition,sources=excluded.sources`, a.Space, out.ProjectID, out.Revision, raw, f.Sources)
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.sources", out.ProjectID)
	})
	if err != nil {
		return api.RepoSet{}, err
	}
	return out, nil
}
func (s *Service) admit(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.RepoRef) (sourceContext, error) {
	var empty sourceContext
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.checkout"); err != nil {
		return empty, err
	}
	v, stamp, err := sources(ctx, tx, a.Space, ref.ProjectID)
	if err != nil {
		return empty, err
	}
	if v.Revision != ref.Revision || len(v.Items) == 0 {
		return empty, access.ErrConflict
	}
	f, err := s.resolve(ctx, tx, a, v, "delivery.checkout")
	if err != nil {
		return empty, err
	}
	if f.Sources != stamp {
		return empty, access.ErrConflict
	}
	return s.choices(ctx, tx, f, ref.Choices)
}
func (s *Service) check(ctx context.Context, tx *sql.Tx, f sourceContext) error {
	live, err := s.admit(ctx, tx, f.Actor, api.RepoRef{ProjectID: f.Set.ProjectID, Revision: f.Set.Revision, Choices: f.Choices})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(live, f) {
		return access.ErrConflict
	}
	return nil
}

// BrowseRepository never accepts a URL or a credential from the browser.
// Checking out the configured ref and selecting another ref are separate
// capabilities. Revalidate both before releasing credentials and on return.
func (s *Service) BrowseRepository(ctx context.Context, in api.RepoBrowse) (api.RepoBrowser, error) {
	if !gitstore.ValidBrowse(in) {
		return api.RepoBrowser{}, access.ErrInvalid
	}
	var f sourceContext
	var registry gitstore.Registry
	var index int
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.check(ctx, tx, f); err != nil {
			return err
		}
		item := f.Set.Items[index]
		if in.Action == "refs" || in.Kind != "" && (item.Kind != in.Kind || item.Ref != in.Ref) {
			if _, err := s.authorize(ctx, tx, f.Actor, in.ProjectID, "delivery.sources"); err != nil {
				return err
			}
		}
		var err error
		registry, err = s.registry(ctx, tx, f.Actor.Space, f.Set.ProjectID)
		return err
	}
	err := s.Run(ctx, "delivery.browse", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		f, err = s.admit(ctx, tx, a, api.RepoRef{ProjectID: in.ProjectID, Revision: in.Revision})
		if err != nil {
			return err
		}
		index = slices.IndexFunc(f.Set.Items, func(v api.RepoSpec) bool { return v.Alias == in.Alias })
		if index < 0 {
			return access.ErrDenied
		}
		return guard(ctx, tx)
	})
	if err != nil {
		return api.RepoBrowser{}, err
	}
	item := f.Set.Items[index]
	var out api.RepoBrowser
	read := func(secret []byte) error {
		var err error
		out, err = registry.Browse(ctx, f.Actor.Space, item, secret, in)
		return err
	}
	if item.CredentialID != "" {
		err = s.Vault.WithConsumer(ctx, f.Actor, item.CredentialID, f.Uses[index], guard, read)
	} else {
		err = read(nil)
	}
	if err != nil {
		return api.RepoBrowser{}, err
	}
	err = s.Run(ctx, "delivery.browse", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != f.Actor {
			return access.ErrDenied
		}
		return guard(ctx, tx)
	})
	if err != nil {
		return api.RepoBrowser{}, err
	}
	return out, nil
}

// A verified push and an interactive checkout are distinct sources. Manual
// choices are limited to the saved aliases and must match the preview SHA.
func (s *Service) collect(ctx context.Context, f sourceContext, event *domain.PushEvent) (bundle, error) {
	if event != nil && len(f.Choices) > 0 {
		return bundle{}, access.ErrInvalid
	}
	b := bundle{Context: f, Meta: api.RepoLock{ID: rand.Text(), ProjectID: f.Set.ProjectID, Revision: f.Set.Revision}}
	// Resolve the exact registry in the authorization transaction before
	// each checkout. Never re-read a different URL after releasing a secret.
	var registry gitstore.Registry
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.check(ctx, tx, f); err != nil {
			return err
		}
		var err error
		if event != nil && event.Tag != "" {
			for _, item := range f.Set.Items {
				if item.Alias == event.Alias && (item.Kind != "tag" || item.Ref != event.Tag) {
					if _, err := s.authorize(ctx, tx, f.Actor, f.Set.ProjectID, "delivery.sources"); err != nil {
						return err
					}
				}
			}
		}
		registry, err = s.registry(ctx, tx, f.Actor.Space, f.Set.ProjectID)
		return err
	}
	// Disclose only the failing stage and only while the caller can
	// still lock this exact source definition.
	failure := func(err error) error {
		if check := s.Bus.DB.Write(ctx, guard); check != nil {
			return check
		}
		return err
	}
	files, err := gitstore.NewWorkspace(ctx)
	if err != nil {
		return bundle{}, failure(err)
	}
	defer files.Close()
	for i, v := range f.Set.Items {
		spec := v
		expected := ""
		for _, choice := range f.Choices {
			if choice.Alias == v.Alias {
				spec.Kind, spec.Ref, expected = choice.Kind, choice.Ref, choice.Commit
				break
			}
		}
		var tagObject string
		if event != nil && spec.Alias == event.Alias {
			if event.Tag == "" {
				spec.Kind, spec.Ref = "sha", event.After
			} else {
				spec.Kind, spec.Ref, tagObject = "tag", event.Tag, event.After
			}
		}
		fetch := func(secret []byte) error {
			var pins []api.RepoPin
			var err error
			if tagObject != "" {
				pins, err = registry.ExportTag(ctx, f.Actor.Space, spec, secret, files, tagObject)
			} else {
				pins, err = registry.Export(ctx, f.Actor.Space, spec, secret, files)
			}
			if err != nil {
				return err
			}
			if expected != "" && (len(pins) == 0 || pins[0].Commit != expected) {
				return access.ErrConflict
			}
			if tagObject != "" && (v.Kind != "tag" || spec.Ref != v.Ref) {
				if len(pins) == 0 {
					return access.ErrConflict
				}
				// Record the resolved commit just like a manual override so later
				// use of the lock checks permission to select another ref.
				b.Context.Choices = []api.RepoChoice{{Alias: v.Alias, Kind: "tag", Ref: spec.Ref, Commit: pins[0].Commit}}
			}
			b.Meta.Pins = append(b.Meta.Pins, pins...)
			return nil
		}
		var err error
		if v.CredentialID != "" {
			err = s.Vault.WithConsumer(ctx, f.Actor, v.CredentialID, f.Uses[i], guard, fetch)
		} else if err = s.Bus.DB.Write(ctx, guard); err == nil {
			err = fetch(nil)
		}
		if err != nil {
			return bundle{}, failure(err)
		}
	}
	count := files.Count()
	b.Meta.Files = &count
	b.Content, err = b.key().Put(ctx, s.Bus.DB, files.Archive)
	if err != nil {
		if !errors.Is(err, gitstore.ErrTree) {
			err = gitstore.ErrArchive
		}
		return bundle{}, failure(err)
	}
	b.Meta.Bytes, b.Meta.Digest, err = blob.Describe(b.Content)
	if err != nil {
		_ = b.key().Remove(s.Bus.DB)
		return bundle{}, err
	}
	b.Meta.CreatedAt = s.Bus.Now().UnixMilli()
	return b, nil
}

func (s *Service) store(ctx context.Context, tx *sql.Tx, b bundle) error {
	if err := s.check(ctx, tx, b.Context); err != nil {
		return err
	}
	v := b.Meta
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := json.Marshal(b.Context)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO delivery_locks(space_id,project_id,id,created_at,metadata,context,content) VALUES(?,?,?,?,?,?,?)", b.Context.Actor.Space, v.ProjectID, v.ID, v.CreatedAt, raw, f, b.Content)
	if err != nil {
		return err
	}
	return s.Audit(ctx, tx, b.Context.Actor, "delivery.lock", v.ID)
}

func (s *Service) Lock(ctx context.Context, in api.RepoRef) (api.RepoLock, error) {
	var f sourceContext
	err := s.Run(ctx, "delivery.lock", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		f, err = s.admit(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return api.RepoLock{}, err
	}
	b, err := s.collect(ctx, f, nil)
	if err != nil {
		return api.RepoLock{}, err
	}
	err = s.Run(ctx, "delivery.lock", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != f.Actor {
			return access.ErrDenied
		}
		return s.store(ctx, tx, b)
	})
	if err != nil {
		_ = b.key().Remove(s.Bus.DB)
		return api.RepoLock{}, err
	}
	return b.Meta, nil
}

func (s *Service) workspace(ctx context.Context, tx *sql.Tx, a access.Subject, project, id string) (bundle, error) {
	var b bundle
	p, err := s.authorize(ctx, tx, a, project, "delivery.checkout")
	if err != nil {
		return b, err
	}
	var raw, f []byte
	err = tx.QueryRowContext(ctx, "SELECT metadata,context,content FROM delivery_locks WHERE space_id=? AND project_id=? AND id=?", a.Space, project, id).Scan(&raw, &f, &b.Content)
	if err != nil || json.Unmarshal(raw, &b.Meta) != nil || json.Unmarshal(f, &b.Context) != nil || b.Meta.ID != id || b.Meta.ProjectID != project || b.Context.Actor != a {
		return bundle{}, access.ErrDenied
	}
	// The archive is immutable and contains only pinned Git sources. Adding a
	// project environment or server cannot change it. Re-admit today's member,
	// repository set, credentials and choices. Keep the original revision on
	// disk for evidence and the stricter checks for in-flight fetches and hooks.
	if b.Context.Set.ProjectID != project || b.Context.Set.Revision != b.Meta.Revision {
		return bundle{}, access.ErrConflict
	}
	source := b.Context
	source.ProjectRevision = p.Revision
	if err = s.check(ctx, tx, source); err != nil {
		return bundle{}, err
	}
	if blob.Inline(b.Content) {
		if b.Meta.Bytes != int64(len(b.Content)) || gitstore.Digest(b.Content) != b.Meta.Digest {
			return bundle{}, access.ErrConflict
		}
	} else {
		// Keep the full archive outside the writer. The stream verifies
		// every chunk, total length and digest again before execution.
		size, digest, err := blob.Describe(b.Content)
		if err != nil || size != b.Meta.Bytes || digest != b.Meta.Digest {
			return bundle{}, access.ErrConflict
		}
	}
	return b, nil
}
