package app

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type imageDefinitionSource interface {
	VerifiedImageDefinition(context.Context, *sql.Tx, access.Subject, string, string, int64) error
}
type imageGraphSource interface {
	InputOperation(context.Context, *sql.Tx, contract.Task, string, string) (string, error)
}
type imageInspector interface {
	InspectImage(context.Context, string) (engine.ImageInfo, error)
}

// The submitted image must originate at a build step on this same engine.
// A matching tag, digest from another graph, or manually typed value is not
// evidence of a build. The optional copy is also bound to its push receipt.
func (s *Service) imageSource(ctx context.Context, tx *sql.Tx, t contract.Task, o operation, port string) (operation, error) {
	graph, ok := s.Graph.(imageGraphSource)
	if !ok {
		return operation{}, access.ErrDenied
	}
	id, err := graph.InputOperation(ctx, tx, t, port, port)
	if err != nil {
		return operation{}, err
	}
	previous, err := load(ctx, tx, t.Actor.Space, id)
	if err != nil || previous.State != "success" || previous.Binding.Actor != t.Actor ||
		previous.ProjectID != o.ProjectID || previous.Host != o.Host || previous.RunID != o.RunID ||
		previous.Binding.Graph != o.Binding.Graph || previous.Image != o.Image || previous.Binding.Policy != o.Binding.Policy {
		return operation{}, access.ErrDenied
	}
	if port == "manifest" {
		if previous.Kind != "push" || previous.Manifest != o.Manifest || previous.Host.Registry == "" || previous.Host.RegistryVersion <= 0 {
			return operation{}, access.ErrDenied
		}
	} else if !object.MatchString(previous.ArtifactID) || previous.Kind != "build" && previous.Kind != "dockerfile" ||
		previous.Kind == "dockerfile" && (previous.Dockerfile == nil || !s.canReadDockerfile(ctx, tx, t.Actor, previous)) {
		return operation{}, access.ErrDenied
	}
	return previous, nil
}

func (s *Service) imageProduct(ctx context.Context, tx *sql.Tx, t contract.Task, o operation, args map[string]string) (api.ImageRegistration, error) {
	var r api.ImageRegistration
	names, ok := s.Delivery.(imageDefinitionSource)
	if !ok || o.RunID != t.Run.ID || o.Job != t.Job.ID || o.ID != o.Job ||
		!domain.Digest(o.Image) || args["image"] != o.Image || o.Manifest != args["manifest"] ||
		o.Manifest != "" && !domain.Digest(o.Manifest) {
		return r, access.ErrDenied
	}
	name, revision, ok := strings.Cut(args["product"], "@")
	rev, err := strconv.ParseInt(revision, 10, 64)
	if !ok || name != o.Name || err != nil || rev <= 0 || strconv.FormatInt(rev, 10) != revision {
		return r, access.ErrDenied
	}
	if err = s.Graph.CheckProjectScope(ctx, tx, t.Actor.Space, t.Run.GraphID, o.ProjectID); err != nil {
		return r, err
	}
	if err = names.VerifiedImageDefinition(ctx, tx, t.Actor, o.ProjectID, name, rev); err != nil {
		return r, err
	}
	build, err := s.imageSource(ctx, tx, t, o, "image")
	if err != nil {
		return r, err
	}
	r.Revision, r.BuiltBy = rev, build.ID
	if o.Manifest != "" {
		push, err := s.imageSource(ctx, tx, t, o, "manifest")
		if err != nil {
			return r, err
		}
		r.PushedBy = push.ID
	}
	return r, nil
}

func (s *Service) guardImageProduct(ctx context.Context, tx *sql.Tx, t contract.Task, live operation) error {
	args := map[string]string{}
	for _, v := range t.Inputs {
		args[v.Name] = v.Value
	}
	r, err := s.imageProduct(ctx, tx, t, live, args)
	if err != nil {
		return err
	}
	if live.Registration == nil || *live.Registration != r {
		return access.ErrDenied
	}
	return nil
}

func inspectRegistration(ctx context.Context, c Engine, o *operation) error {
	client, ok := c.(imageInspector)
	if !ok || o.Registration == nil {
		return access.ErrDenied
	}
	info, err := client.InspectImage(ctx, o.Image)
	if err != nil {
		return err
	}
	if info.ID != o.Image || info.OS+"/"+info.Architecture != o.Host.Platform || info.Size < 0 {
		return access.ErrConflict
	}
	o.Bytes = info.Size
	return nil
}

// Read only the image identity and the evidence a user can still access.
// Registry tags and mutable repository settings never act as version IDs.
func (s *Service) visibleImageProduct(ctx context.Context, tx *sql.Tx, a access.Subject, o operation) bool {
	r := o.Registration
	if r == nil || r.Revision < 1 || o.Kind != "record" || o.State != "success" || !domain.Digest(o.Image) ||
		(o.Manifest != "") != (r.PushedBy != "") || o.Manifest != "" && !domain.Digest(o.Manifest) ||
		s.Background(ctx, tx, a, "engine.read", contract.Scope(o.Binding.Graph.ID)) != nil {
		return false
	}
	live, _, err := s.bind(ctx, tx, a, o.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
	if err != nil || live.Host.Engine != o.Host.Engine || live.Host.Fingerprint != o.Host.Fingerprint || live.Host.Platform != o.Host.Platform {
		return false
	}
	valid := func(v operation) bool {
		return v.ProjectID == o.ProjectID && v.Host == o.Host && v.State == "success" && v.Image == o.Image && v.RunID == o.RunID && v.Binding.Graph == o.Binding.Graph
	}
	build, err := load(ctx, tx, a.Space, r.BuiltBy)
	if err != nil || !valid(build) || build.Kind != "build" && build.Kind != "dockerfile" || build.Kind == "dockerfile" && !s.canReadDockerfile(ctx, tx, a, build) {
		return false
	}
	if r.PushedBy != "" {
		push, err := load(ctx, tx, a.Space, r.PushedBy)
		if err != nil || !valid(push) || push.Kind != "push" || push.Manifest != o.Manifest || o.Host.Registry == "" {
			return false
		}
	}
	return true
}

func (s *Service) ImageProductVersions(ctx context.Context, in api.ImageProductQuery) (api.ImageProductPage, error) {
	out := api.ImageProductPage{Items: []api.ImageProductVersion{}}
	if in.Offset < 0 || len(in.Name) > 40 || in.ID != "" && (!object.MatchString(in.ID) || in.Offset != 0) {
		return out, access.ErrInvalid
	}
	err := s.LocalRead(ctx, "containers.image_versions", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.read(ctx, tx, a, in.ProjectID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT id FROM containers_operations
 WHERE space_id=? AND project_id=? AND state='success'
 AND json_extract(CAST(snapshot AS TEXT),'$.kind')='record'
 AND (?='' OR id=?) AND (?='' OR json_extract(CAST(snapshot AS TEXT),'$.name')=?)
 ORDER BY created_at DESC,id DESC`, a.Space, in.ProjectID, in.ID, in.ID, in.Name, in.Name)
		if err != nil {
			return err
		}
		defer rows.Close()
		skip := in.Offset
		for rows.Next() {
			var id string
			if err = rows.Scan(&id); err != nil {
				return err
			}
			o, err := load(ctx, tx, a.Space, id)
			if err != nil {
				return err
			}
			if o.ProjectID != in.ProjectID || !s.visibleImageProduct(ctx, tx, a, o) {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			if len(out.Items) == 50 {
				out.More = true
				break
			}
			out.Items = append(out.Items, api.ImageProductVersion{ID: id, Name: o.Name, Registration: *o.Registration, Host: o.Host, Graph: o.Binding.Graph, RunID: o.RunID, Image: o.Image, Manifest: o.Manifest, CreatedAt: o.FinishedAt, Bytes: o.Bytes})
		}
		return rows.Err()
	})
	if err != nil {
		return api.ImageProductPage{}, err
	}
	return out, nil
}
