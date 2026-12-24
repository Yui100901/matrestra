package domain

import (
	"encoding/json"
	"errors"
	"github.com/Yui100901/matrestra/api"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var objectID = regexp.MustCompile(`^[A-Z2-7]{26}$`)
var fingerprint = regexp.MustCompile(`^SHA256:[a-zA-Z0-9+/]{43}$`)
var unixUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,30}$`)
var secret = regexp.MustCompile(`(?i)(-----BEGIN .*PRIVATE KEY|(?:password|passwd|token|secret|authorization|api[_-]?key)["']?\s*[:=]\s*\S|://[^/\s]+:[^/\s]+@|\bbearer\s+[a-z0-9._-]+)`)

type Builder struct {
	Space       string `json:"space"`
	Fingerprint string `json:"fingerprint"`
	User        string `json:"user"`
}

func Builders(raw string) ([]Builder, error) {
	var out []Builder
	if raw == "" {
		return nil, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || dec.Decode(&out) != nil || out == nil {
		return nil, errors.New("invalid builder settings")
	}
	for _, v := range out {
		if v.Space == "" || !fingerprint.MatchString(v.Fingerprint) || !unixUser.MatchString(v.User) || v.User == "root" {
			return nil, errors.New("invalid builder identity")
		}
	}
	return out, nil
}

func Version(ref string) (string, int64, bool) {
	id, v, ok := strings.Cut(ref, "@")
	n, err := strconv.ParseInt(v, 10, 64)
	return id, n, ok && err == nil && n > 0 && strconv.FormatInt(n, 10) == v && objectID.MatchString(id)
}

func ValidProfile(p api.BuildProfile) bool {
	return Products(p.Products) && (p.ID == "" && p.Revision == 0 || objectID.MatchString(p.ID) && p.Revision > 0) && p.ProjectID != "" && p.ProjectID == p.Machine.ProjectID &&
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
