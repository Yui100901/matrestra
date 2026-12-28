package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	sshexec "github.com/Yui100901/matrestra/internal/platform/remote"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
	"golang.org/x/crypto/ssh"
)

type build struct {
	WorkspaceRoot string
	Environment   environment
	Definition    api.BuildProfile
	Target        remote.Target
	Sources       bundle
	Workspace     original
	Credential    string
	Secret        api.VaultUse
}

func argument(t contract.Task, name string) string {
	for _, v := range t.Inputs {
		if v.Name == name {
			return v.Value
		}
	}
	return ""
}

func (s *Service) prepareBuild(ctx context.Context, tx *sql.Tx, t contract.Task) (build, error) {
	var b build
	id, rev, ok := domain.Version(argument(t, "profile"))
	if !ok {
		return b, access.ErrDenied
	}
	p, err := currentProfile(ctx, tx, t.Actor.Space, id)
	if err != nil {
		return b, err
	}
	if p.Definition.Revision != rev || len(missingOutputs(p.Definition, t.Uses)) > 0 {
		return b, access.ErrConflict
	}
	if s.Graph == nil {
		return b, access.ErrDenied
	}
	if err := s.Graph.CheckProjectScope(ctx, tx, t.Actor.Space, t.Run.GraphID, p.Definition.ProjectID); err != nil {
		return b, err
	}
	if t.RetryExit75 && (!p.Definition.RetrySafe || argument(t, "credential") != "") {
		return b, access.ErrDenied
	}
	if err = gateAllows(ctx, tx, graphResource(t.Actor.Space, t.Run.GraphID), t.Actor.Space, p.Definition.ProjectID, api.GraphRef{ID: t.Run.GraphID, Version: t.Run.Version}); err != nil {
		return b, err
	}
	b.Definition = p.Definition
	if _, err := s.authorize(ctx, tx, t.Actor, p.Definition.ProjectID, "delivery.build"); err != nil {
		return b, err
	}
	defaults, err := runtimeSettings(ctx, tx, t.Actor.Space, p.Definition.ProjectID)
	if err != nil {
		return b, err
	}
	b.WorkspaceRoot = defaults.Effective.WorkspaceRoot
	b.Target, err = s.builder(ctx, tx, t.Actor, p.Definition.Machine)
	if err != nil {
		return b, err
	}
	if b.Target.Binding != p.Binding {
		return b, access.ErrConflict
	}
	b.Environment, err = s.environment(ctx, tx, t.Actor, p.Definition.Machine, graphVariables(t.Ports, t.Environment)...)
	if err != nil {
		return b, err
	}
	if id := argument(t, "workspace"); id != "" {
		if argument(t, "repository") != "" {
			return b, access.ErrInvalid
		}
		if _, err = s.authorize(ctx, tx, t.Actor, p.Definition.ProjectID, "delivery.artifacts"); err != nil {
			return b, err
		}
		if err = s.Graph.GuardArtifact(ctx, tx, t, id); err != nil {
			return b, err
		}
		b.Workspace, err = s.readOriginal(ctx, tx, t.Actor.Space, api.ArtifactRef{ProjectID: p.Definition.ProjectID, ID: id})
		if err != nil {
			return b, err
		}
		if t.Run.Source == "UPSTREAM" && b.Workspace.Meta.RunID != t.Run.Parent {
			return b, access.ErrDenied
		}
		if b.Workspace.Meta.Product.Kind != "directory" || len(b.Workspace.Meta.Digest) != 64 {
			return b, access.ErrInvalid
		}
	} else if repo := argument(t, "repository"); repo != "" {
		b.Sources, err = s.workspace(ctx, tx, t.Actor, p.Definition.ProjectID, repo)
		if err != nil {
			return b, err
		}
	}
	if ref := argument(t, "credential"); ref != "" {
		if len(p.Definition.Products) > 0 {
			return b, access.ErrDenied
		}
		credential, v, ok := domain.Version(ref)
		if !ok {
			return b, access.ErrDenied
		}
		b.Credential = credential
		b.Secret, err = s.Vault.Resolve(ctx, tx, t.Actor, credential, api.VaultUse{Purpose: "delivery", Kind: "job", Target: "build." + id, Version: v})
		if err != nil {
			return b, err
		}
	}
	return b, nil
}

func (s *Service) AuthorizeBuild(ctx context.Context, tx *sql.Tx, t contract.Task) error {
	_, err := s.prepareBuild(ctx, tx, t)
	if errors.Is(err, access.ErrInvalid) {
		return access.ErrDenied
	}
	return err
}

func (s *Service) LookupBuild(ctx context.Context, t contract.Task) (api.BuildResult, error) {
	var out api.BuildResult
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var raw []byte
		err := tx.QueryRowContext(ctx, "SELECT result FROM delivery_builds WHERE space_id=? AND id=?", t.Actor.Space, t.Job.ID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			out.Status = "failed"
			return nil
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &out); err != nil {
			return err
		}
		if out.Actor != t.Actor.Member || out.RunID != t.Run.ID || out.Step != t.Step || out.Iteration != t.Iteration {
			return access.ErrDenied
		}
		return nil
	})
	return out, err
}

func capture(r *api.BuildResult, reply runner.Reply, private bool) {
	if !slices.Contains([]string{"success", "failed", "timeout"}, reply.Status) || reply.Status == "success" && reply.Exit != 0 {
		return
	}
	r.Status = reply.Status
	r.Exit = reply.Exit
	if r.Status == "failed" && reply.Exit == -1 {
		switch reply.Failure {
		case "executor_platform":
			r.Log = "控制端未包含适用于该系统和架构的交付执行器。请核对构建机架构及安装包，未执行构建脚本。"
		case "executor_start":
			r.Log = "交付执行器启动或校验失败。请检查非 root 账号、基础命令和临时目录执行权限，未执行构建脚本。"
		case "seal_unavailable":
			r.Log = "构建机无法封存输入。请检查 Linux memfd、文件封存权限和 /proc，未执行构建脚本。"
		case "workspace_excluded":
			r.Log = "历史工作目录含有应排除的文件，请从原提交重新归档。未执行构建脚本。"
		case "workspace_unavailable":
			r.Log = "无法创建独立构建目录。请检查项目执行设置、SSH 用户的写入权限和目录是否包含符号链接，未执行构建脚本。"
		case "source_full":
			r.Log = "构建机临时盘空间或配额不足。清理空间后可重试，未执行构建脚本。"
		case "source_io":
			r.Log = "构建机无法解包源码。请检查临时目录权限和文件系统路径支持后重试，未执行构建脚本。"
		case "source_invalid":
			if r.WorkspaceArtifact != "" {
				r.Log = "历史工作目录传输或校验失败。请核验所选目录原件，未执行构建脚本。"
			} else {
				r.Log = "源码归档传输或校验失败。请核对锁定记录并重新传输，未执行构建脚本。"
			}
		}
		if r.Log != "" {
			return
		}
	}
	if private {
		return
	}
	for _, v := range strings.Split(reply.Log, "\n") {
		if len(r.Log) > 16384 {
			break
		}
		r.Log += sanitize.Redact(v) + "\n"
	}
	r.Log = strings.TrimSuffix(r.Log, "\n")
	if r.Status == "success" {
		if utf8.RuneCountInString(reply.Output) > 1024 || strings.ContainsAny(reply.Output, "\r\n\x00") || sanitize.Redact(reply.Output) != reply.Output {
			r.Status = "failed"
		} else {
			r.Output = reply.Output
		}
	}
}

func (s *Service) RunBuild(ctx context.Context, t contract.Task) (api.BuildResult, error) {
	var b build
	failed := api.BuildResult{Status: "failed"}
	if err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		b, err = s.prepareBuild(ctx, tx, t)
		return err
	}); err != nil {
		return failed, nil
	}
	p := b.Definition
	r := api.BuildResult{ID: t.Job.ID, ProjectID: p.ProjectID, ProfileID: p.ID, ProfileRevision: p.Revision, NodeID: p.Machine.Target, GraphID: t.Run.GraphID, Version: t.Run.Version, RunID: t.Run.ID, Step: t.Step, Iteration: t.Iteration, Actor: t.Actor.Member, Repository: b.Sources.Meta.ID, WorkspaceArtifact: b.Workspace.Meta.ID, InputDigest: t.Run.InputDigest, Source: t.Run.Source, Status: "review", Exit: -1}
	guard := func(ctx context.Context, tx *sql.Tx) error {
		if err := s.Graph.GuardTask(ctx, tx, t); err != nil {
			return err
		}
		live, err := s.prepareBuild(ctx, tx, t)
		if err != nil {
			return err
		}
		if live.WorkspaceRoot != b.WorkspaceRoot || live.Target != b.Target || live.Secret != b.Secret || live.Sources.Meta.Digest != b.Sources.Meta.Digest || live.Workspace.Meta.ID != b.Workspace.Meta.ID || live.Workspace.Meta.Digest != b.Workspace.Meta.Digest || live.Workspace.Meta.Product != b.Workspace.Meta.Product ||
			!slices.Equal(live.Workspace.Meta.ExcludePaths, b.Workspace.Meta.ExcludePaths) || !slices.Equal(live.Definition.ExcludePaths, p.ExcludePaths) || live.Environment.stamp != b.Environment.stamp {
			return access.ErrConflict
		}
		return nil
	}
	// A committed marker is deliberately inconclusive. Query recovery can
	// report a recorded outcome but can never run the script a second time.
	mark := func(ctx context.Context, tx *sql.Tx) error {
		if err := guard(ctx, tx); err != nil {
			return err
		}
		r.StartedAt = s.Bus.Now().UnixMilli()
		raw, err := buildReceipt(r, b.WorkspaceRoot)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO delivery_builds(space_id,project_id,id,started_at,status,result,updated_at) VALUES(?,?,?,?,?,?,?)", t.Actor.Space, r.ProjectID, r.ID, r.StartedAt, r.Status, raw, r.StartedAt); err != nil {
			return err
		}
		return s.Audit(ctx, tx, t.Actor, "delivery.start", r.ID)
	}
	var reply runner.Reply
	in := intake{s: s, b: b, result: &r, space: t.Actor.Space, guard: guard}
	defer func() { s.discardProducts(t.Actor.Space, in.items) }()
	err := s.Connect(ctx, t.Actor, b.Target, guard, func(client *ssh.Client) error {
		send := func(secret []byte) error {
			var source io.Reader
			if b.Workspace.Meta.ID != "" || b.Sources.Meta.ID != "" {
				var rc io.ReadCloser
				var err error
				if b.Workspace.Meta.ID != "" {
					// Older workspace snapshots may predate automatic exclusions.
					// Reject those before sending any original bytes to another host.
					if b.Workspace.Meta.Product.Path == "." {
						if err := b.Workspace.check(ctx, s, t.Actor.Space, nil); err != nil {
							reply = runner.Reply{Status: "failed", Exit: -1, Failure: "source_invalid"}
							if errors.Is(err, domain.ErrWorkspaceExcluded) {
								reply.Failure = "workspace_excluded"
							}
							return nil
						}
					}
					rc, err = b.Workspace.open(ctx, s, t.Actor.Space)
				} else {
					rc, err = b.Sources.key().Open(ctx, s.Bus.DB, b.Sources.Content)
				}
				if err != nil {
					reply = runner.Reply{Status: "failed", Exit: -1, Failure: "source_invalid"}
					return nil
				}
				defer rc.Close()
				source = rc
			}
			request := runner.New(t, p, b.Sources.Meta, source)
			if b.Workspace.Meta.ID != "" {
				request.WorkspaceDigest = b.Workspace.Meta.Digest
				request.SourceWorkspace = b.Workspace.Meta.Product.Path == "."
				request.SourceExcludes = b.Workspace.Meta.ExcludePaths
				request.Env["MATRESTRA_WORKSPACE_ARTIFACT_ID"] = b.Workspace.Meta.ID
			}
			request.WorkspaceRoot = b.WorkspaceRoot
			request.Variables = b.Environment.values
			request.PrivateEnvironment = b.Environment.private
			request.Secret = secret
			var err error
			session := sshexec.Session{Client: client, Recheck: func() error { return s.Bus.DB.Write(ctx, guard) }}
			reply, err = runner.Build(session, request, in.receiver(ctx))
			return err
		}
		if b.Credential != "" {
			return s.Vault.WithConsumer(ctx, t.Actor, b.Credential, b.Secret, mark, send)
		}
		if err := s.Bus.DB.Write(ctx, mark); err != nil {
			return err
		}
		return send(nil)
	})
	if err != nil {
		return s.LookupBuild(ctx, t)
	}
	in.finish(reply)
	if r.Status == "review" {
		return r, nil
	}
	var items []original
	if r.Status == "success" {
		items = in.items
	}
	err = s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if len(items) > 0 {
			if err := guard(ctx, tx); err != nil {
				return err
			}
		}
		for _, item := range items {
			if err := s.register(ctx, tx, t.Actor, item); err != nil {
				return err
			}
			r.Artifacts = append(r.Artifacts, item.Meta.ID)
			r.ProductNames = append(r.ProductNames, item.Meta.Product.Name)
		}
		if len(items) > 0 {
			aliases := domain.OutputAliases(p)
			r.Aliases = &aliases
		}
		r.FinishedAt = s.Bus.Now().UnixMilli()
		raw, err := buildReceipt(r, b.WorkspaceRoot)
		if err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "UPDATE delivery_builds SET status=?,result=?,updated_at=? WHERE space_id=? AND id=? AND status='review'", r.Status, raw, r.FinishedAt, t.Actor.Space, r.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, t.Actor, "delivery.build", r.ID+"."+r.Status)
	})
	if err != nil {
		r.Artifacts, r.ProductNames, r.Aliases = nil, nil, nil
	} else if r.Status == "success" {
		in.items = nil // ownership transferred to the committed artifact rows
	}
	return r, err
}

func BuildOutputs(r api.BuildResult) []api.GraphValue {
	if r.Status != "success" {
		return nil
	}
	out := []api.GraphValue{{Name: "build", Value: r.ID}, {Name: "exit", Value: strconv.Itoa(r.Exit)}, {Name: "value", Value: r.Output}}
	if len(r.ProductNames) == 0 {
		// Durable results written before named outputs are queried after an upgrade.
		for i, key := range []string{"artifact", "secondary"} {
			if i < len(r.Artifacts) {
				out = append(out, api.GraphValue{Name: key, Value: r.Artifacts[i]})
			}
		}
		return out
	}
	if len(r.ProductNames) != len(r.Artifacts) || r.Aliases == nil {
		return nil
	}
	for i, name := range r.ProductNames {
		id := r.Artifacts[i]
		if name == r.Aliases.Artifact {
			out = append(out, api.GraphValue{Name: "artifact", Value: id})
		}
		if name == r.Aliases.Secondary {
			out = append(out, api.GraphValue{Name: "secondary", Value: id})
		}
		out = append(out, api.GraphValue{Name: api.ProductPort(name), Value: id})
	}
	return out
}
