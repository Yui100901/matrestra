package domain

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/hostpolicy"
)

var objectID = regexp.MustCompile(`^[A-Z2-7]{26}$`)
var secret = regexp.MustCompile(`(?i)(-----BEGIN .*PRIVATE KEY|(?:password|passwd|token|secret|authorization|api[_-]?key)["']?\s*[:=]\s*\S|://[^/\s]+:[^/\s]+@|\bbearer\s+[a-z0-9._-]+)`)

type Builder = hostpolicy.Builder

func Builders(raw string) ([]Builder, error) { return hostpolicy.Builders(raw) }

func Version(ref string) (string, int64, bool) {
	id, v, ok := strings.Cut(ref, "@")
	n, err := strconv.ParseInt(v, 10, 64)
	return id, n, ok && err == nil && n > 0 && strconv.FormatInt(n, 10) == v && objectID.MatchString(id)
}

func ValidProfile(p api.BuildProfile) bool {
	_, err := WorkspacePaths(p.Products, p.ExcludePaths)
	return err == nil && Products(p.Products) && (p.ID == "" && p.Revision == 0 || objectID.MatchString(p.ID) && p.Revision > 0) && p.ProjectID != "" && p.ProjectID == p.Machine.ProjectID &&
		p.Machine.Purpose == "AUTOMATE" && p.Machine.Field == "summary" &&
		p.Timeout >= 1 && p.Timeout <= 1800 && strings.TrimSpace(p.Name) != "" && utf8.RuneCountInString(p.Name) <= 100 && !strings.ContainsAny(p.Name, "\x00\n\r") &&
		strings.TrimSpace(p.Script) != "" && len(p.Script) <= 32768 && !strings.ContainsAny(p.Script, "\x00\r") && !secret.MatchString(p.Name) && !secret.MatchString(p.Script)
}

func Shell() api.StepSpec {
	return api.StepSpec{Provider: "delivery", Type: "delivery.shell", Title: "Shell 构建", Version: 1, Recovery: "query", Timeout: 1860,
		Permissions: []string{"delivery.build", "projects.automate", "ssh.use"},
		Inputs: []api.GraphPort{
			{Name: "profile", Kind: "text", Label: "构建配置标识@版本", Required: true},
			{Name: "repository", Kind: "repository", Label: "已锁定仓库"},
			{Name: "workspace", Kind: "artifact", Label: "工作目录原件（与仓库二选一）"},
			{Name: "credential", Kind: "credential", Label: "构建凭据"},
		},
		Outputs: []api.GraphPort{
			{Name: "build", Kind: "text", Label: "构建标识", Required: true},
			{Name: "exit", Kind: "integer", Label: "退出码", Required: true},
			{Name: "value", Kind: "text", Label: "单行输出"},
			{Name: "artifact", Kind: "artifact", Label: "主产物"},
			{Name: "secondary", Kind: "artifact", Label: "次产物"},
		}}
}
