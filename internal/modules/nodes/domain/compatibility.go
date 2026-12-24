package domain

import (
	"slices"

	"github.com/Yui100901/matrestra/api"
)

// Contains asks whether every value of b remains valid under a.
func contains(a, b api.FieldSpec) bool {
	if a.Type != b.Type || a.Unit != b.Unit {
		return false
	}
	if a.Minimum != nil && (b.Minimum == nil || *a.Minimum > *b.Minimum) {
		return false
	}
	if a.Maximum != nil && (b.Maximum == nil || *a.Maximum < *b.Maximum) {
		return false
	}
	if a.MaxLength < b.MaxLength {
		return false
	}
	if len(a.Choices) > 0 {
		if len(b.Choices) == 0 {
			return false
		}
		for _, v := range b.Choices {
			if !slices.Contains(a.Choices, v) {
				return false
			}
		}
	}
	return true
}

func changes(path string, old, next []api.FieldSpec, input bool) []string {
	warnings := []string{}
	left, right := map[string]api.FieldSpec{}, map[string]api.FieldSpec{}
	for _, f := range old {
		left[f.Key] = f
	}
	for _, f := range next {
		right[f.Key] = f
	}
	for _, a := range old {
		name := path + "." + a.Key
		b, ok := right[a.Key]
		if ok && (a.Access != b.Access || a.FreshSeconds != b.FreshSeconds) {
			warnings = append(warnings, name+" 新鲜度或许可条件变化")
		}
		switch {
		case !ok:
			warnings = append(warnings, name+" 已移除")
		case input && (!contains(b, a) || !a.Required && b.Required):
			warnings = append(warnings, name+" 输入范围或必填要求变化")
		case !input && (!contains(a, b) || a.Required && !b.Required):
			warnings = append(warnings, name+" 输出范围或保证变化")
		}
	}
	if input {
		for _, f := range next {
			if _, ok := left[f.Key]; !ok && f.Required {
				warnings = append(warnings, path+"."+f.Key+" 新增必填输入")
			}
		}
	}
	return warnings
}

// Reports are written by existing devices and read by existing clients.
// A change in either direction can require a coordinated upgrade.
func reports(path string, old, next []api.FieldSpec) []string {
	out := append(changes(path, old, next, true), changes(path, old, next, false)...)
	slices.Sort(out)
	return slices.Compact(out)
}

func Breaking(old, next api.NodeSchema) []string {
	out := reports("property", old.Properties, next.Properties)
	events := map[string]api.EventSpec{}
	for _, e := range next.Events {
		events[e.Key] = e
	}
	for _, e := range old.Events {
		n, ok := events[e.Key]
		path := "event." + e.Key
		if !ok {
			out = append(out, path+" 已移除")
			continue
		}
		if e.Access != n.Access || e.FreshSeconds != n.FreshSeconds {
			out = append(out, path+" 新鲜度或许可条件变化")
		}
		out = append(out, reports(path, e.Fields, n.Fields)...)
	}
	actions := map[string]api.ActionSpec{}
	for _, a := range next.Actions {
		actions[a.Key] = a
	}
	for _, a := range old.Actions {
		b, ok := actions[a.Key]
		path := "action." + a.Key
		if !ok {
			out = append(out, path+" 已移除")
			continue
		}
		if a.Confirm != b.Confirm {
			out = append(out, path+" 状态确认字段变化")
		}
		if a.Risk != b.Risk || a.Access != b.Access {
			out = append(out, path+" 风险或许可条件变化")
		}
		out = append(out, changes(path+".input", a.Inputs, b.Inputs, true)...)
		out = append(out, changes(path+".output", a.Outputs, b.Outputs, false)...)
	}
	slices.Sort(out)
	return out
}
