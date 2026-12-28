// Package domain compiles the typed canvas without storage, network or
// provider imports. The host supplies descriptors for this installation.
package domain

import (
	"cmp"
	"encoding/json"
	"errors"
	"math"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

var name = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
var stepName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}\.[a-z][a-z0-9_]{0,47}$`)
var opaqueID = regexp.MustCompile(`^[A-Z2-7]{26}$`)
var privateName = regexp.MustCompile(`(?i)(?:password|passwd|token|secret|authorization|api[_-]?key|credential|private[_-]?key)$`)
var reference = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}@[1-9][0-9]{0,15}$`)
var sensitive = regexp.MustCompile(`(?i)(-----BEGIN .*PRIVATE KEY|(?:password|token|passwd|secret|authorization|api[_-]?key)\s*[:=]\s*\S|://[^/\s]+:[^/\s]+@)`)
var channels = []string{"MANUAL", "API", "WEBHOOK", "CRON", "UPSTREAM", "FLOW_CALL", "RESOURCE_EVENT", "APP"}

func Sources(values []string) bool {
	return values != nil && unique(values, func(v string) bool { return slices.Contains(channels, v) })
}

func unique(values []string, valid func(string) bool) bool {
	seen := map[string]bool{}
	for _, v := range values {
		if !valid(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

func Text(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsAny(s, "\x00\r\n") && !sensitive.MatchString(s)
}

// SafePort also applies to incomplete drafts whose step is not installed.
func SafePort(p api.GraphPort) bool {
	if q := p.Product; q != nil {
		_, ok := api.PortProduct(api.ProductPort(q.Name))
		if p.Kind != "artifact" || !ok || q.Kind != "file" && q.Kind != "directory" ||
			q.Path == "" || !Text(q.Path, len(q.Path)) || path.IsAbs(q.Path) || path.Clean(q.Path) != q.Path ||
			strings.ContainsAny(q.Path, "\\:") || q.Path == ".." || strings.HasPrefix(q.Path, "../") ||
			q.Path == "." && q.Kind != "directory" {
			return false
		}
	}
	return !strings.HasPrefix(strings.ToUpper(p.Name), "MATRESTRA_") && (!privateName.MatchString(p.Name) || p.Kind == "credential")
}

func ValidValue(p api.GraphPort, v string) bool {
	if !SafePort(p) || !Text(v, 1024) || p.Required && strings.TrimSpace(v) == "" {
		return false
	}
	switch p.Kind {
	case "text":
		return true
	case "integer":
		n, err := strconv.ParseInt(v, 10, 64)
		return err == nil && strconv.FormatInt(n, 10) == v
	case "multi":
		var items []string
		return json.Unmarshal([]byte(v), &items) == nil && items != nil && len(items) <= p.Limit && (!p.Required || len(items) > 0) &&
			unique(items, func(x string) bool { return slices.Contains(p.Options, x) })
	case "repository", "artifact":
		return opaqueID.MatchString(v)
	case "number":
		f, e := strconv.ParseFloat(v, 64)
		return e == nil && !math.IsInf(f, 0) && !math.IsNaN(f) && json.Valid([]byte(v))
	case "boolean":
		return v == "true" || v == "false"
	case "select":
		return slices.Contains(p.Options, v)
	case "credential":
		return reference.MatchString(v)
	}
	return false
}

// A fixed setting is a server-supplied start input. Never accept a fallback,
// caller override, or a binding to a credential or other opaque object.
func ValidSetting(p api.GraphPort) bool {
	return p.Setting != nil && opaqueID.MatchString(p.Setting.ID) && p.Setting.Version > 0 &&
		p.Default == nil && len(p.Overrides) == 0 && SafePort(p) &&
		(p.Kind == "number" || p.Kind == "boolean" || p.Kind == "text")
}

// Dynamic product names belong only to the installed delivery handler.
// Do not mutate the shared v1 spec: old plans pin its entire JSON digest.
func productOutput(s api.StepSpec, port string) (api.GraphPort, bool) {
	if s.Provider != "delivery" || s.Type != "delivery.shell" || s.Version != 1 {
		return api.GraphPort{}, false
	}
	name, ok := api.PortProduct(port)
	if !ok {
		return api.GraphPort{}, false
	}
	return api.GraphPort{Name: port, Label: name, Kind: "artifact"}, true
}

func validPorts(ports []api.GraphPort) bool {
	return checkPorts(ports, false)
}

func checkPorts(ports []api.GraphPort, entry bool) bool {
	if len(ports) > 32 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range ports {
		if !entry && p.Product != nil {
			return false
		}
		if p.Setting != nil && (!entry || !ValidSetting(p)) {
			return false
		}
		if !SafePort(p) || !name.MatchString(p.Name) || seen[p.Name] || !Text(p.Label, 100) || !slices.Contains([]string{"text", "number", "boolean", "select", "credential", "integer", "multi", "repository", "artifact"}, p.Kind) {
			return false
		}
		seen[p.Name] = true
		if p.Kind == "multi" && (p.Limit < 1 || p.Limit > len(p.Options)) || p.Kind != "multi" && p.Limit != 0 {
			return false
		}
		if (p.Kind == "select" || p.Kind == "multi") != (len(p.Options) > 0) || len(p.Options) > 32 || !unique(p.Options, func(v string) bool { return strings.TrimSpace(v) != "" && Text(v, 128) }) {
			return false
		}
		if p.Default != nil && !ValidValue(p, *p.Default) || p.Overrides != nil && !Sources(p.Overrides) {
			return false
		}
	}
	return true
}

type key struct {
	kind    string
	version int64
}
type Registry struct{ steps map[key]api.StepSpec }

func clone[T any](v T) T {
	b, _ := json.Marshal(v)
	var out T
	_ = json.Unmarshal(b, &out)
	return out
}

// NewRegistry rejects ambiguous or unowned versions before serving requests.
func NewRegistry(extensions ...api.StepSpec) (*Registry, error) {
	r := &Registry{steps: make(map[key]api.StepSpec)}
	all := builtins()
	for _, spec := range extensions {
		if spec.Provider == "engine" {
			return nil, errors.New("reserved provider")
		}
		all = append(all, spec)
	}
	for _, s := range all {
		k := key{s.Type, s.Version}
		if _, ok := r.steps[k]; ok {
			return nil, errors.New("duplicate step version: " + s.Type + "@" + strconv.FormatInt(s.Version, 10))
		}
		if !stepName.MatchString(s.Type) || !strings.HasPrefix(s.Type, s.Provider+".") || s.Version < 1 || s.Version > 1<<31 || s.Timeout < 1 || s.Timeout > 86400 ||
			!slices.Contains([]string{"recompute", "query", "manual"}, s.Recovery) || strings.TrimSpace(s.Title) == "" || !Text(s.Title, 80) ||
			!unique(s.Permissions, stepName.MatchString) || !validPorts(s.Inputs) || !validPorts(s.Outputs) {
			return nil, errors.New("invalid step descriptor: " + s.Type)
		}
		r.steps[k] = clone(s)
	}
	return r, nil
}

func (r *Registry) Catalog() []api.StepSpec {
	out := make([]api.StepSpec, 0, len(r.steps))
	for _, s := range r.steps {
		out = append(out, clone(s))
	}
	slices.SortFunc(out, func(a, b api.StepSpec) int {
		return cmp.Or(cmp.Compare(a.Type, b.Type), cmp.Compare(a.Version, b.Version))
	})
	return out
}

func builtins() []api.StepSpec {
	port := func(k, t, label string) api.GraphPort {
		return api.GraphPort{Name: k, Kind: t, Label: label, Required: true}
	}
	var specs []api.StepSpec
	add := func(kind, title string, inputs, outputs []api.GraphPort) {
		if inputs == nil {
			inputs = []api.GraphPort{}
		}
		if outputs == nil {
			outputs = []api.GraphPort{}
		}
		specs = append(specs, api.StepSpec{Provider: "engine", Type: "engine." + kind, Version: 1, Title: title, Inputs: inputs, Outputs: outputs, Permissions: []string{}, Timeout: 10, Recovery: "recompute"})
	}
	add("start", "开始", nil, nil)
	add("end", "结束", nil, nil)
	add("parallel", "并行", nil, nil)
	add("join", "汇合", nil, nil)
	add("branch", "条件分支", []api.GraphPort{port("condition", "boolean", "条件")}, nil)
	add("switch", "多路选择", []api.GraphPort{port("case", "text", "选项")}, nil)
	add("call", "调用执行图", []api.GraphPort{port("graph", "text", "执行图标识"), port("entry", "text", "入口")}, []api.GraphPort{port("run", "text", "子运行标识")})
	add("wait", "等待", []api.GraphPort{port("seconds", "number", "等待秒数")}, nil)
	for _, op := range []struct{ kind, title, typ, result string }{
		{"add", "相加", "number", "number"}, {"greater", "大于", "number", "boolean"}, {"concat", "拼接", "text", "text"},
	} {
		add(op.kind, op.title, []api.GraphPort{port("left", op.typ, "左值"), port("right", op.typ, "右值")}, []api.GraphPort{port("value", op.result, "结果")})
	}
	return specs
}
