package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type inspection struct {
	Change       api.ProjectChange
	Impact       api.ProjectImpact
	Bindings     []string
	GroupsDigest string
	Remove       []link
	Dependencies []contract.SceneUse
	ActiveScenes []contract.SceneUse `json:",omitempty"`
}

var entryID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,80}$`)

func named(name string) bool {
	return name != "" && name == strings.TrimSpace(name) && utf8.RuneCountInString(name) <= 100 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (s *Service) inspect(ctx context.Context, tx *sql.Tx, a access.Subject, c api.ProjectChange) (inspection, error) {
	v := inspection{Change: c, Impact: api.ProjectImpact{
		NextRevision: c.Revision + 1, References: []string{}, Environments: []string{}, Scenes: []string{},
		SceneDetails: []api.ProjectSceneImpact{}, EnvironmentDetails: []api.ProjectEnvironment{}, Removals: []api.ProjectRemoval{},
	}}
	// Ordinary name operations may not carry a target change. Validate at
	// both preview and apply, including requests from older clients.
	if c.Action != "link" && (c.Target != "" || c.TargetRevision != 0 || c.Entry != "" || len(c.Fields) > 0) ||
		c.Action != "unlink" && c.Reference != "" ||
		c.Action != "link" && c.Action != "environment" && (c.Environment != "" || c.EnvironmentRevision != 0) {
		return v, access.ErrInvalid
	}
	if c.DistinctName && c.Action != "create" {
		return v, access.ErrInvalid
	}
	if c.Description != "" && ((c.Action != "create" && c.Action != "edit") ||
		c.Description != strings.TrimSpace(c.Description) || utf8.RuneCountInString(c.Description) > 500 ||
		strings.IndexFunc(c.Description, unicode.IsControl) >= 0) {
		return v, access.ErrInvalid
	}
	if c.Action == "create" {
		if !named(c.Name) || c.ProjectID != "" || c.Revision != 0 {
			return v, access.ErrInvalid
		}
		if err := s.Check(ctx, tx, "projects.create"); err != nil {
			return v, err
		}
		if !c.DistinctName {
			return v, nil
		}
		// Duplicate names are supported for existing clients. The collection
		// can ask for a same-name warning, scoped to projects it can see.
		allow, err := s.ScopeFilter(ctx, tx, "projects.read")
		if err != nil {
			return v, err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id FROM project_workspaces WHERE space_id=? AND retired=0 AND name=?", a.Space, c.Name)
		if err != nil {
			return v, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return v, err
			}
			if allow(contract.Scope(id)) {
				return v, access.ErrConflict
			}
		}
		return v, rows.Err()
	}
	if !slices.Contains([]string{"rename", "edit", "environment", "link", "unlink", "delete"}, c.Action) {
		return v, access.ErrInvalid
	}
	point := "projects.manage"
	if c.Action == "link" || c.Action == "unlink" {
		point = "projects.link"
	}
	if err := s.Demand(ctx, tx, point, contract.Scope(c.ProjectID)); err != nil {
		return v, err
	}
	p, err := workspace(ctx, tx, a.Space, c.ProjectID)
	if err != nil {
		return v, err
	}
	if p.Revision != c.Revision {
		return v, access.ErrConflict
	}
	envs, err := environments(ctx, tx, a.Space, c.ProjectID)
	if err != nil {
		return v, err
	}
	switch c.Action {
	case "rename", "edit":
		if !named(c.Name) {
			return v, access.ErrInvalid
		}
	case "environment", "link":
		if c.Environment != "" {
			if !slices.ContainsFunc(envs, func(e api.ProjectEnvironment) bool {
				return e.ID == c.Environment && e.Revision == c.EnvironmentRevision
			}) {
				return v, access.ErrConflict
			}
			v.Impact.Environments = append(v.Impact.Environments, c.Environment)
		} else if c.EnvironmentRevision != 0 || c.Action == "link" {
			return v, access.ErrInvalid
		}
		if c.Action == "environment" {
			if !named(c.Name) {
				return v, access.ErrInvalid
			}
			for _, e := range envs {
				if e.ID != c.Environment && e.Name == c.Name {
					return v, access.ErrConflict
				}
			}
			return v, nil
		}
		if !entryID.MatchString(c.Entry) || len(c.Fields) == 0 || len(c.Fields) > 64 || c.Target == "" {
			return v, access.ErrInvalid
		}
		allow, err := s.ScopeFilter(ctx, tx, "catalog.read")
		if err != nil {
			return v, err
		}
		items, err := s.Summaries(ctx, tx, a.Space, []string{c.Target}, allow)
		if err != nil {
			return v, err
		}
		resource, ok := items[c.Target]
		if !ok {
			return v, access.ErrDenied
		}
		if resource.Revision != c.TargetRevision {
			return v, access.ErrConflict
		}
		if err := s.Bus.Require(ctx, tx, resource.Owner); err != nil {
			return v, access.ErrDenied
		}
		facts, err := s.Facts(ctx, tx, a.Space, resource)
		if err != nil {
			return v, err
		}
		if facts.Capability < 1 {
			return v, access.ErrConflict
		}
		for i, k := range c.Fields {
			if !slices.Contains(facts.Fields, k) || slices.Contains(c.Fields[:i], k) {
				return v, access.ErrInvalid
			}
		}
		var duplicate bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_references
   WHERE space_id=? AND project_id=? AND environment=? AND target=? AND entry=?)`, a.Space, p.ID, c.Environment, c.Target, c.Entry).Scan(&duplicate); err != nil {
			return v, err
		}
		if duplicate {
			return v, access.ErrConflict
		}
		v.GroupsDigest = facts.GroupsDigest
		v.Impact.Capability = facts.Capability
		v.Impact.Resource = &resource
		v.Impact.RequiresProof = true
	case "unlink", "delete":
		if (c.Action == "unlink") != (c.Reference != "") {
			return v, access.ErrInvalid
		}
		v.Remove, err = links(ctx, tx, a.Space, p.ID, c.Reference)
		if err != nil {
			return v, err
		}
		if c.Action == "unlink" && len(v.Remove) != 1 {
			return v, access.ErrDenied
		}
		var scopes []api.Scope
		if c.Action == "delete" {
			if len(v.Remove) > 0 {
				if err := s.Demand(ctx, tx, "projects.link", contract.Scope(p.ID)); err != nil {
					return v, err
				}
			}
			scopes = append(scopes, contract.Scope(p.ID))
			for _, e := range envs {
				v.Impact.Environments = append(v.Impact.Environments, e.ID)
			}
		}
		for _, l := range v.Remove {
			scopes = append(scopes, l.scope())
			v.Impact.References = append(v.Impact.References, l.ID)
			if c.Action == "unlink" {
				v.Impact.Environments = append(v.Impact.Environments, l.Environment)
			}
		}
		v.Bindings, err = s.AffectedBindings(ctx, tx, a.Space, "projects", scopes)
		if err != nil {
			return v, err
		}
		v.Impact.Grants = len(v.Bindings)
		if s.Scenes != nil {
			v.Dependencies, err = s.Scenes(ctx, tx, a.Space, v.Impact.References)
			if err != nil {
				return v, err
			}
			v.Impact.Blocked = len(v.Dependencies) != 0
		}
		v.Impact.RequiresProof = true
	}
	if v.Impact.RequiresProof {
		// Resource users still block removal. Once unblocked, deleting
		// the whole project also makes standalone scenes unavailable.
		if c.Action == "delete" && !v.Impact.Blocked && s.ProjectScenes != nil {
			v.ActiveScenes, err = s.ProjectScenes(ctx, tx, a.Space, p.ID)
			if err != nil {
				return v, err
			}
		}
		if err := s.visibleImpact(ctx, tx, a, &v, envs); err != nil {
			return v, err
		}
		// Bind both the visible preview and the underlying links, scene
		// dependencies and exact set of affected binding IDs.
		raw, err := json.Marshal(v)
		if err != nil {
			return v, err
		}
		digest := sha256.Sum256(raw)
		v.Impact.Stamp = hex.EncodeToString(digest[:])
	}
	return v, nil
}

func (s *Service) Preview(ctx context.Context, in api.ProjectChange) (api.ProjectImpact, error) {
	var out api.ProjectImpact
	err := s.Run(ctx, "projects.preview", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		v, err := s.inspect(ctx, tx, a, in)
		if err != nil {
			return err
		}
		out = v.Impact
		return nil
	})
	if err != nil {
		return api.ProjectImpact{}, err
	}
	return out, nil
}

// The full inspection still blocks removal and binds the ticket. Managing
// a project does not confer read access to its catalog or scene dependencies.
func (s *Service) visibleImpact(ctx context.Context, tx *sql.Tx, a access.Subject, v *inspection, envs []api.ProjectEnvironment) error {
	out := &v.Impact
	out.References = []string{}
	out.HiddenReferences = len(v.Remove) > 0
	if err := s.Demand(ctx, tx, "projects.read", contract.Scope(v.Change.ProjectID)); err != nil {
		if errors.Is(err, access.ErrDenied) {
			out.Environments = []string{}
			return nil
		}
		return err
	}
	for _, env := range envs {
		if v.Change.Action == "delete" || slices.Contains(out.Environments, env.ID) {
			out.EnvironmentDetails = append(out.EnvironmentDetails, env)
		}
	}
	if err := s.visibleScenes(ctx, tx, v); err != nil {
		return err
	}
	if len(v.Remove) == 0 {
		return nil
	}
	allow, err := s.ScopeFilter(ctx, tx, "catalog.read")
	if err != nil && !errors.Is(err, access.ErrDenied) {
		return err
	}
	if err == nil {
		ids := make([]string, 0, len(v.Remove))
		for _, link := range v.Remove {
			ids = append(ids, link.Target)
		}
		resources, err := s.Summaries(ctx, tx, a.Space, ids, allow)
		if err != nil {
			return err
		}
		for _, link := range v.Remove {
			if resource, ok := resources[link.Target]; ok {
				out.References = append(out.References, link.ID)
				out.Removals = append(out.Removals, api.ProjectRemoval{
					ID: link.ID, Name: resource.Name, Entry: link.Entry, Fields: link.Fields,
				})
			}
		}
		out.HiddenReferences = len(out.References) != len(v.Remove)
	}
	return nil
}

func (s *Service) visibleScenes(ctx context.Context, tx *sql.Tx, v *inspection) error {
	out := &v.Impact
	if len(v.Dependencies) == 0 && len(v.ActiveScenes) == 0 {
		return nil
	}
	visible, err := s.ScopeFilter(ctx, tx, "scenes.read")
	if errors.Is(err, access.ErrDenied) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, scenes := range [][]contract.SceneUse{v.ActiveScenes, v.Dependencies} {
		for _, scene := range scenes {
			scope := scene.Scope
			if scope.Project != v.Change.ProjectID || !visible(scope) {
				continue
			}
			out.Scenes = append(out.Scenes, scope.Object)
			out.SceneDetails = append(out.SceneDetails, api.ProjectSceneImpact{
				ID: scope.Object, Name: scene.Name, Environment: scope.Environment,
			})
		}
	}
	return nil
}

func (s *Service) Review(ctx context.Context, in api.ProjectReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "projects.change", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		v, err := s.inspect(ctx, tx, a, in.Change)
		if err != nil {
			return nil, err
		}
		if !v.Impact.RequiresProof || v.Impact.Blocked || (in.Stamp != "" && in.Stamp != v.Impact.Stamp) {
			return nil, access.ErrConflict
		}
		return v, nil
	})
}

func (s *Service) Apply(ctx context.Context, in api.ApplyProject) (api.Project, error) {
	var out api.Project
	err := s.Run(ctx, "projects.apply", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		c := in.Change
		v, err := s.inspect(ctx, tx, a, c)
		if err != nil {
			return err
		}
		if v.Impact.Blocked {
			return access.ErrConflict
		}
		if c.Action != "create" && in.RequestID != "" || !v.Impact.RequiresProof && in.Token != "" {
			return access.ErrInvalid
		}
		if v.Impact.RequiresProof {
			if err := s.ConsumeImpact(ctx, tx, in.Token, "projects.change", v); err != nil {
				return err
			}
		}
		out.UpdatedAt = s.Bus.Now().UnixMilli()
		id := c.ProjectID
		target := id
		switch c.Action {
		case "create":
			id, err = access.CreationID(a, "projects.create", in.RequestID)
			if err != nil {
				return err
			}
			if in.RequestID != "" {
				var exists bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM project_workspaces WHERE space_id=? AND id=?)", a.Space, id).Scan(&exists); err != nil {
					return err
				}
				if exists {
					return access.ErrConflict
				}
			}
			target = id
			_, err = tx.ExecContext(ctx, "INSERT INTO project_workspaces(space_id,id,name,revision,description,updated_at) VALUES(?,?,?,1,?,?)", a.Space, id, c.Name, c.Description, out.UpdatedAt)
		case "environment":
			env := c.Environment
			if env == "" {
				env = rand.Text()
				_, err = tx.ExecContext(ctx, "INSERT INTO project_environments(space_id,project_id,id,name,revision) VALUES(?,?,?,?,1)", a.Space, id, env, c.Name)
			} else {
				_, err = tx.ExecContext(ctx, "UPDATE project_environments SET name=?,revision=revision+1 WHERE space_id=? AND project_id=? AND id=? AND revision=?", c.Name, a.Space, id, env, c.EnvironmentRevision)
			}
			target = id + "." + env
		case "link":
			l := link{ID: rand.Text(), Target: c.Target, Revision: 1}
			raw, e := json.Marshal(c.Fields)
			if e != nil {
				return e
			}
			if err := s.Link(ctx, tx, l.key(a.Space)); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO project_references(space_id,project_id,environment,id,target,target_revision,capability,entry,fields,groups_digest,revision)
    VALUES(?,?,?,?,?,?,?,?,?,?,1)`, a.Space, id, c.Environment, l.ID, l.Target, c.TargetRevision, v.Impact.Capability, c.Entry, raw, v.GroupsDigest)
			target = id + "." + l.ID
		case "delete", "unlink":
			for _, l := range v.Remove {
				if err := s.Unlink(ctx, tx, l.key(a.Space)); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, "DELETE FROM project_references WHERE space_id=? AND id=? AND project_id=?", a.Space, l.ID, id); err != nil {
					return err
				}
				if err := s.Audit(ctx, tx, a, "projects.detach", id+"."+l.ID); err != nil {
					return err
				}
			}
			if c.Action == "delete" {
				_, err = tx.ExecContext(ctx, "DELETE FROM project_environments WHERE space_id=? AND project_id=?", a.Space, id)
			}
		}
		if err != nil {
			return err
		}
		if c.Action != "create" {
			err = tx.QueryRowContext(ctx, `UPDATE project_workspaces SET revision=revision+1,
    name=CASE WHEN ? IN ('rename','edit') THEN ? ELSE name END,
    description=CASE WHEN ?='edit' THEN ? ELSE description END, updated_at=?,
    retired=? WHERE space_id=? AND id=? AND revision=? RETURNING name,description`,
				c.Action, c.Name, c.Action, c.Description, out.UpdatedAt, c.Action == "delete", a.Space, id, c.Revision).Scan(&out.Name, &out.Description)
			if err != nil {
				return checked(err)
			}
		} else {
			out.Name, out.Description = c.Name, c.Description
		}
		out.ID = id
		out.Revision = v.Impact.NextRevision
		out.Retired = c.Action == "delete"
		return s.Audit(ctx, tx, a, "projects."+c.Action, target+"."+strconv.FormatInt(out.Revision, 10))
	})
	return out, err
}
