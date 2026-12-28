package engine

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/runtimeenv"
)

// Only a definite negative response can release an in-flight build's lock.
// Transport loss, conflicting output and failed inspection require review.
var ErrBuildFailed = errors.New("engine reported build failure")

var stepLine = regexp.MustCompile(`^Step ([1-9][0-9]{0,8})/([1-9][0-9]{0,8}) : (ADD|ARG|CMD|COPY|ENTRYPOINT|ENV|EXPOSE|FROM|HEALTHCHECK|LABEL|MAINTAINER|ONBUILD|RUN|SHELL|STOPSIGNAL|USER|VOLUME|WORKDIR)(?:\s|$)`)

func failureSummary(detail string) string {
	s := strings.ToLower(detail)
	switch {
	case strings.Contains(s, "no space left"), strings.Contains(s, "quota exceeded"):
		return "引擎存储空间或配额不足"
	case strings.Contains(s, "parse error"), strings.Contains(s, "unknown instruction"):
		return "请检查 Dockerfile 语法和构建器兼容性"
	case strings.Contains(s, "requires buildkit"):
		return "该指令需要 BuildKit，当前使用经典构建器"
	case strings.Contains(s, "pull access denied"), strings.Contains(s, "manifest unknown"):
		return "基础镜像不可用，请检查名称、平台和引擎访问权限"
	case strings.Contains(s, "excluded by .dockerignore"), strings.Contains(s, "copy failed"), strings.Contains(s, "add failed"):
		return "请检查上下文相对路径和忽略规则"
	case strings.Contains(s, "non-zero code"):
		return "构建指令返回非零状态，请检查依赖和网络要求"
	}
	return "引擎报告构建失败，请核对最后一条构建指令"
}

// The stream includes arbitrary command output, credentials, image names and
// paths. Retain only allowlisted instruction names, progress and fixed hints.
func dockerfileEvents(src io.Reader, emit func(string) error) (string, error) {
	scan := bufio.NewScanner(src)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	var id string
	for scan.Scan() {
		var row struct {
			Error          string
			ErrorDetail    *struct{ Message string }
			Aux            *struct{ ID string }
			Stream, Status string
		}
		if json.Unmarshal(scan.Bytes(), &row) != nil {
			return "", ErrReply
		}
		if row.Error != "" || row.ErrorDetail != nil {
			if id != "" || row.Aux != nil {
				return "", ErrReply
			}
			if row.ErrorDetail != nil {
				row.Error += " " + row.ErrorDetail.Message
			}
			if err := emit(failureSummary(row.Error)); err != nil {
				return "", err
			}
			return "", ErrBuildFailed
		}
		if row.Aux != nil {
			if !domain.Digest(row.Aux.ID) || id != "" {
				return "", ErrReply
			}
			id = row.Aux.ID
		} else if row.Stream == "" && row.Status == "" {
			return "", ErrReply
		}
		if fields := stepLine.FindStringSubmatch(row.Stream); fields != nil {
			if err := emit("步骤 " + fields[1] + "/" + fields[2] + " · " + fields[3]); err != nil {
				return "", err
			}
		}
	}
	if scan.Err() != nil || id == "" {
		return "", ErrReply
	}
	return id, nil
}

// An engine can send response headers before consuming the entire request.
// A success receipt must also match the bytes read by the transport.
type contextUpload struct {
	src      io.Reader
	hash     hash.Hash
	digest   string
	complete atomic.Bool
}

func (u *contextUpload) Read(p []byte) (int, error) {
	n, err := u.src.Read(p)
	if n > 0 {
		u.hash.Write(p[:n])
	}
	if err == io.EOF {
		if "sha256:"+hex.EncodeToString(u.hash.Sum(nil)) != u.digest {
			return n, domain.ErrImage
		}
		u.complete.Store(true)
	}
	return n, err
}

// BuildDockerfile uses only the SSH-backed Engine client. Do not pass any
// implicit credentials, manager environment, local paths or tags. Each build
// argument must have been explicitly bound to a reviewed ordinary setting.
func (c *Client) BuildDockerfile(ctx context.Context, input *domain.BuildContext, platform string, emit func(string) error) (string, error) {
	if platform != c.host.Platform || input == nil || emit == nil || !domain.BuildPaths(".", input.Dockerfile) {
		return "", domain.ErrBuildPath
	}
	query := url.Values{"version": {"1"}, "networkmode": {"none"}, "rm": {"1"}, "forcerm": {"1"}, "platform": {platform}, "dockerfile": {input.Dockerfile}}
	if len(input.Arguments) > 0 {
		for name, value := range input.Arguments {
			if !runtimeenv.BuildName(name) || !runtimeenv.ValidValue(value) {
				return "", domain.ErrBuildPath
			}
		}
		encoded, err := json.Marshal(input.Arguments)
		if err != nil {
			return "", domain.ErrBuildPath
		}
		query.Set("buildargs", string(encoded))
	}
	body, err := input.Open(ctx)
	if err != nil {
		return "", err
	}
	upload := &contextUpload{src: body, hash: sha256.New(), digest: input.Digest}
	resp, err := c.requestBody(ctx, "POST", "/build?"+query.Encode(), "application/x-tar", upload)
	if err != nil {
		// Transport errors may contain the request URL including buildargs.
		if len(input.Arguments) > 0 {
			return "", ErrReply
		}
		return "", err
	}
	defer resp.Body.Close()
	id, err := dockerfileEvents(resp.Body, emit)
	if err != nil {
		return "", err
	}
	if !upload.complete.Load() || c.check(ctx) != nil || c.guard(ctx) != nil {
		return "", ErrReply
	}
	if _, err = c.InspectImage(ctx, id); err != nil {
		return "", ErrReply
	}
	return id, nil
}
