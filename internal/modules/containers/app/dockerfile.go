package app

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"reflect"
	"strings"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/modules/containers/engine"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type dockerfileBuilder interface {
	BuildDockerfile(context.Context, *domain.BuildContext, string, func(string) error) (string, error)
}

type graphArgumentSource interface {
	BuildArguments(context.Context, *sql.Tx, access.Subject, string, []api.BuildArgument) (map[string]string, error)
}

func (s *Service) dockerfileArguments(ctx context.Context, tx *sql.Tx, t contract.Task, project string) (map[string]string, error) {
	if len(t.BuildArgs) == 0 {
		return nil, nil
	}
	v, ok := s.Graph.(graphArgumentSource)
	if !ok {
		return nil, access.ErrDenied
	}
	return v.BuildArguments(ctx, tx, t.Actor, project, t.BuildArgs)
}

// Running project-defined Dockerfile instructions also requires permission to
// build. An independent project server has no deployment's reference grant,
// so require project automation explicitly in addition to its server checks.
func (s *Service) dockerfileGrant(ctx context.Context, tx *sql.Tx, t contract.Task, o operation) (string, error) {
	if s.Graph.CheckProjectScope(ctx, tx, t.Actor.Space, t.Run.GraphID, o.ProjectID) != nil ||
		s.Graph.GuardArtifact(ctx, tx, t, o.ArtifactID) != nil {
		return "", access.ErrDenied
	}
	scope := projects.Scope(o.ProjectID)
	checks := []access.ObjectCheck{{Point: "delivery.build", Target: scope}}
	if len(t.BuildArgs) > 0 {
		checks = append(checks, access.ObjectCheck{Point: "projects.settings", Target: scope})
	}
	if strings.HasPrefix(o.Host.TargetID, serverPrefix) {
		checks = append(checks, access.ObjectCheck{Point: "projects.automate", Target: scope})
	}
	return s.GrantStamp(ctx, tx, t.Actor, checks...)
}

func (s *Service) planDockerfile(ctx context.Context, tx *sql.Tx, t contract.Task, o operation, p Policy, args map[string]string) (step, error) {
	root, file := args["context"], args["dockerfile"]
	if !domain.BuildPaths(root, file) || !object.MatchString(args["artifact"]) {
		return step{}, access.ErrDenied
	}
	o.ArtifactID = args["artifact"]
	grant, err := s.dockerfileGrant(ctx, tx, t, o)
	if err != nil {
		return step{}, err
	}
	ref := api.ArtifactRef{ID: o.ArtifactID, ProjectID: o.ProjectID}
	meta, walk, err := s.Delivery.VerifiedBuildDirectory(ctx, tx, t.Actor, ref)
	if err != nil || walk == nil || meta.ProjectID != o.ProjectID || meta.ID != o.ArtifactID || meta.Platform != o.Host.Platform ||
		meta.Product.Kind != "directory" || !domain.Digest("sha256:"+meta.Digest) || t.Run.Source == "UPSTREAM" && meta.RunID != t.Run.Parent {
		return step{}, access.ErrDenied
	}
	values, err := s.dockerfileArguments(ctx, tx, t, o.ProjectID)
	if err != nil {
		return step{}, err
	}
	o.BuildGrant = grant
	o.Digest = "sha256:" + meta.Digest
	o.Dockerfile = &api.DockerfileReceipt{Context: root, Dockerfile: file, Log: []string{"正在复验目录原件和构建上下文"}}
	for _, arg := range t.BuildArgs {
		o.Dockerfile.Arguments = append(o.Dockerfile.Arguments, arg.Name)
	}
	return step{op: o, policy: p, artifact: meta, directory: walk, buildArgs: values}, nil
}

func (s *Service) canReadDockerfile(ctx context.Context, tx *sql.Tx, a access.Subject, o operation) bool {
	if s.Background(ctx, tx, a, "delivery.build", projects.Scope(o.ProjectID)) != nil {
		return false
	}
	live, _, err := s.bind(ctx, tx, a, o.Host.ContainerTarget, "containers.read", api.GraphRef{}, false)
	return err == nil && live.Host.Engine == o.Host.Engine && live.Host.Fingerprint == o.Host.Fingerprint
}

func buildFailure(err error) string {
	switch {
	case errors.Is(err, domain.ErrBuildPath):
		return "找不到有效的 Dockerfile，请核对目录和相对路径"
	case errors.Is(err, domain.ErrIgnore):
		return "无法解析 Docker 忽略规则，请检查 .dockerignore"
	case errors.Is(err, domain.ErrBuildStorage):
		return "上下文暂存失败，请检查磁盘空间和配额"
	}
	return "目录复验或目标授权失败，请检查原件与服务器绑定"
}

func (s *Service) runDockerfile(ctx context.Context, t contract.Task, d step) (api.ContainerOperation, error) {
	o := &d.op
	args := d.buildArgs
	defer clear(args)
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.stepGuard(t, *o)(ctx, tx); err != nil {
			return err
		}
		grant, err := s.dockerfileGrant(ctx, tx, t, *o)
		if err != nil || grant != o.BuildGrant {
			return access.ErrDenied
		}
		current, err := s.dockerfileArguments(ctx, tx, t, o.ProjectID)
		if err != nil || !maps.Equal(current, args) {
			return access.ErrDenied
		}
		live, _, err := s.Delivery.VerifiedBuildDirectory(ctx, tx, t.Actor, api.ArtifactRef{ID: o.ArtifactID, ProjectID: o.ProjectID})
		if err != nil || !reflect.DeepEqual(live, d.artifact) {
			return access.ErrConflict
		}
		return nil
	}
	progress := func() error {
		next := *o
		if err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if err := guard(ctx, tx); err != nil {
				return err
			}
			return storeOperation(ctx, tx, t.Actor, &next)
		}); err != nil {
			return err
		}
		o.Revision = next.Revision
		return nil
	}
	receipt := o.Dockerfile
	note := func(line string) {
		if len(receipt.Log) >= 100 {
			receipt.Log = receipt.Log[1:]
		}
		receipt.Log = append(receipt.Log, line)
	}
	started := false
	input, err := domain.PrepareBuild(ctx, d.directory, receipt.Context, receipt.Dockerfile)
	if err == nil {
		defer input.Close()
		input.Arguments = args
		o.Bytes = input.Bytes
		receipt.ContextDigest, receipt.FileDigest, receipt.Entries = input.Digest, input.FileDigest, input.Entries
		note("上下文已校验，正在连接指定 Docker 引擎")
		err = progress()
	}
	if err == nil {
		err = s.Connect(ctx, t.Actor, o.Binding.Machine, d.policy, guard, func(c Engine) error {
			builder, ok := c.(dockerfileBuilder)
			if !ok {
				return access.ErrDenied
			}
			note("引擎已确认，正在提交 Dockerfile")
			if err := progress(); err != nil {
				return err
			}
			started = true
			var last time.Time
			id, err := builder.BuildDockerfile(ctx, input, o.Host.Platform, func(line string) error {
				note(line)
				if time.Since(last) < time.Second {
					return nil
				}
				last = time.Now()
				return progress()
			})
			if err != nil {
				return err
			}
			if !domain.Digest(id) {
				return engine.ErrReply
			}
			o.Image = id
			return nil
		})
	}
	finishErr := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if e := s.Bus.CheckLease(ctx, tx, t.Job); e != nil {
			return e
		}
		if !started {
			note(buildFailure(err))
			return s.finish(ctx, tx, t.Actor, o, "failed", "build_preparation_failed", nil)
		}
		if errors.Is(err, engine.ErrBuildFailed) {
			return s.finish(ctx, tx, t.Actor, o, "failed", "build_failed", nil)
		}
		if err != nil || !domain.Digest(o.Image) || guard(ctx, tx) != nil {
			o.Image = ""
			note("未能确认构建结果，请在原引擎核对镜像，系统不会自动重建")
			return s.finish(ctx, tx, t.Actor, o, "review", "lost_receipt", nil)
		}
		note("已核验镜像标识和平台")
		return s.finish(ctx, tx, t.Actor, o, "success", "verified", nil)
	})
	return o.ContainerOperation, finishErr
}
