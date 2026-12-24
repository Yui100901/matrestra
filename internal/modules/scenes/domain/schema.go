// Package domain defines the portable role, operation and port constraints.
package domain

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/fields"
)

var reserved = regexp.MustCompile(`(?i)(password|passwd|token|secret|authorization|api_?key|credential|private_?key)$`)

func public(key string) bool { return fields.Key(key) && !reserved.MatchString(key) }

func schema(specs []api.FieldSpec) bool {
	if len(specs) > 32 || !fields.Payload(specs) {
		return false
	}
	for _, v := range specs {
		if !public(v.Key) {
			return false
		}
	}
	return true
}

func Template(v api.SceneTemplate) bool {
	if !fields.Name(v.Name) || v.ProjectID == "" || len(v.Roles) > 32 || !schema(v.Inputs) || !schema(v.Outputs) {
		return false
	}
	seen := map[string]bool{}
	total := int64(0)
	for _, r := range v.Roles {
		if !public(r.Key) || seen[r.Key] || r.TypeID == "" || r.Capability < 1 || r.Count < 1 || r.Count > 64 || len(r.Fields) < 1 || len(r.Fields) > 32 {
			return false
		}
		seen[r.Key] = true
		total += r.Count
		for i, field := range r.Fields {
			prefix, key, ok := strings.Cut(field, ".")
			if !ok || !slices.Contains([]string{"property", "action", "event"}, prefix) || !public(key) || slices.Contains(r.Fields[:i], field) {
				return false
			}
		}
	}
	return total <= 64
}

func Compatible(r api.SceneRole, t api.NodeType) bool {
	if r.TypeID != t.ID || r.Capability != t.Version || t.Kind != "device" {
		return false
	}
	for _, name := range r.Fields {
		kind, key, _ := strings.Cut(name, ".")
		switch kind {
		case "property":
			if !slices.ContainsFunc(t.Schema.Properties, func(f api.FieldSpec) bool { return f.Key == key }) {
				return false
			}
		case "event":
			if !slices.ContainsFunc(t.Schema.Events, func(f api.EventSpec) bool { return f.Key == key }) {
				return false
			}
		case "action":
			if !slices.ContainsFunc(t.Schema.Actions, func(f api.ActionSpec) bool { return f.Key == key && f.Risk == "normal" }) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func Role(t api.SceneTemplate, key string) (api.SceneRole, bool) {
	for _, v := range t.Roles {
		if v.Key == key {
			return v, true
		}
	}
	return api.SceneRole{}, false
}

func Matches(t api.SceneTemplate, v api.SceneInstance) bool {
	if v.ProjectID != t.ProjectID || v.TemplateID != t.ID || v.TemplateVersion != t.Version || v.Environment == "" || !fields.Name(v.Name) || v.Disabled {
		return false
	}
	counts := map[string]int64{}
	for i, b := range v.Bindings {
		if _, ok := Role(t, b.Role); !ok || b.Reference == "" || b.Target == "" || b.TargetRevision < 1 || b.Entry == "" {
			return false
		}
		for _, a := range v.Bindings[:i] {
			if a.Target == b.Target || a.Reference == b.Reference {
				return false
			}
		}
		counts[b.Role]++
	}
	for _, r := range t.Roles {
		if counts[r.Key] != r.Count {
			return false
		}
	}
	return true
}

func Field(list []api.FieldSpec, key string) (api.FieldSpec, bool) {
	for _, f := range list {
		if f.Key == key {
			return f, true
		}
	}
	return api.FieldSpec{}, false
}

// Subset disallows widening an input or exposing a new result field.
func Subset(set, subset []api.FieldSpec) bool {
	if !schema(subset) {
		return false
	}
	for _, f := range subset {
		base, ok := Field(set, f.Key)
		if !ok || !fields.Contains(base, f) || base.Required && !f.Required {
			return false
		}
	}
	return true
}

func Required(list []api.FieldSpec) bool {
	return slices.ContainsFunc(list, func(f api.FieldSpec) bool { return f.Required })
}

// Arguments bind a declared source value or one validated scalar literal.
// Name matching is exact. No target identifiers or expression language.
func Arguments(args []api.SceneArgument, source, destination []api.FieldSpec) bool {
	if len(args) > 32 {
		return false
	}
	seen := map[string]bool{}
	for _, arg := range args {
		f, ok := Field(destination, arg.Key)
		if !ok || seen[arg.Key] || !public(arg.Key) || (arg.From == "") == (arg.LiteralJSON == "") {
			return false
		}
		seen[arg.Key] = true
		if arg.From != "" {
			from, ok := Field(source, arg.From)
			if !ok || !fields.Contains(f, from) || f.Required && !from.Required {
				return false
			}
		} else {
			if len(arg.LiteralJSON) > 4096 || !json.Valid([]byte(arg.LiteralJSON)) {
				return false
			}
			data, err := json.Marshal(map[string]json.RawMessage{arg.Key: json.RawMessage(arg.LiteralJSON)})
			if err != nil || !fields.Values([]api.FieldSpec{f}, data) {
				return false
			}
		}
	}
	for _, f := range destination {
		if f.Required && !seen[f.Key] {
			return false
		}
	}
	return true
}

func Map(args []api.SceneArgument, values map[string]json.RawMessage, fieldsOut []api.FieldSpec) (string, bool) {
	out := map[string]json.RawMessage{}
	for _, a := range args {
		if a.From != "" {
			if v, ok := values[a.From]; ok {
				out[a.Key] = v
			}
		} else {
			out[a.Key] = json.RawMessage(a.LiteralJSON)
		}
	}
	data, err := json.Marshal(out)
	return string(data), err == nil && fields.Values(fieldsOut, data)
}
