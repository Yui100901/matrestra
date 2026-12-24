// Package domain contains the portable, versioned node capability rules.
package domain

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
)

var key = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

func Name(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 80 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func numeric(v float64, integer bool) bool {
	return !math.IsInf(v, 0) && !math.IsNaN(v) && (!integer || (math.Trunc(v) == v && math.Abs(v) <= 9007199254740991))
}

func policy(fresh int64, access string) bool {
	return fresh >= 0 && fresh <= 86400 && (access == "" || access == "free" || access == "licensed")
}

func payload(specs []api.FieldSpec) bool {
	for _, f := range specs {
		if f.Access != "" || f.FreshSeconds != 0 {
			return false
		}
	}
	return fields(specs)
}

func fields(specs []api.FieldSpec) bool {
	if len(specs) > 100 {
		return false
	}
	used := map[string]bool{}
	for _, f := range specs {
		if !policy(f.FreshSeconds, f.Access) || !key.MatchString(f.Key) || used[f.Key] || f.Unit != "" && (!Name(f.Unit) || len(f.Unit) > 32) {
			return false
		}
		used[f.Key] = true
		switch f.Type {
		case "integer", "number":
			if f.MaxLength != 0 || len(f.Choices) != 0 {
				return false
			}
			for _, v := range []*float64{f.Minimum, f.Maximum} {
				if v != nil && !numeric(*v, f.Type == "integer") {
					return false
				}
			}
			if f.Minimum != nil && f.Maximum != nil && *f.Minimum > *f.Maximum {
				return false
			}
		case "boolean":
			if f.Minimum != nil || f.Maximum != nil || len(f.Choices) > 0 || f.MaxLength != 0 || f.Unit != "" {
				return false
			}
		case "string":
			if f.Minimum != nil || f.Maximum != nil || f.MaxLength < 1 || f.MaxLength > 4096 || len(f.Choices) > 64 || f.Unit != "" {
				return false
			}
			seen := map[string]bool{}
			for _, v := range f.Choices {
				if !Name(v) || utf8.RuneCountInString(v) > f.MaxLength || seen[v] {
					return false
				}
				seen[v] = true
			}
		default:
			return false
		}
	}
	return true
}

func Definition(t api.NodeType) bool {
	if !Name(t.Name) || !slices.Contains([]string{"device", "server", "software", "custom"}, t.Kind) {
		return false
	}
	schema := t.Schema
	if schema.Properties == nil || schema.Actions == nil || schema.Events == nil || !fields(schema.Properties) || len(schema.Events) > 100 || len(schema.Actions) > 100 {
		return false
	}
	events, actions := map[string]bool{}, map[string]bool{}
	for _, e := range schema.Events {
		if !key.MatchString(e.Key) || events[e.Key] || e.Fields == nil || !policy(e.FreshSeconds, e.Access) || !payload(e.Fields) {
			return false
		}
		events[e.Key] = true
	}
	for _, a := range schema.Actions {
		if a.RetrySafe && a.Risk != "normal" || !key.MatchString(a.Key) || actions[a.Key] || !slices.Contains([]string{"normal", "high"}, a.Risk) ||
			!slices.Contains([]string{"free", "licensed"}, a.Access) || a.Inputs == nil || a.Outputs == nil || !payload(a.Inputs) || !payload(a.Outputs) {
			return false
		}
		if a.Confirm != "" {
			// Only an explicit, required scalar input can be matched against a
			// reported property. A similar name alone does not imply confirmation.
			confirmed := false
			for _, f := range a.Inputs {
				if f.Key == a.Confirm && f.Required {
					for _, prop := range schema.Properties {
						if prop.Key == a.Confirm && prop.Type == f.Type && prop.Unit == f.Unit {
							confirmed = true
						}
					}
				}
			}
			if !confirmed {
				return false
			}
		}
		actions[a.Key] = true
	}
	return true
}

// Values validates a JSON object against the published property, event,
// input or output fields. Missing required values and extra fields fail.
func Values(specs []api.FieldSpec, data []byte) bool {
	if !fields(specs) || !utf8.Valid(data) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	v := map[string]any{}
	for dec.More() {
		k, err := dec.Token()
		name, ok := k.(string)
		if err != nil || !ok || len(v) >= len(specs) {
			return false
		}
		if _, exists := v[name]; exists {
			return false
		}
		x, err := dec.Token()
		if err != nil {
			return false
		}
		if _, nested := x.(json.Delim); nested {
			return false
		}
		v[name] = x
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return false
	}
	if _, err := dec.Token(); err != io.EOF {
		return false
	}
	for _, f := range specs {
		x, ok := v[f.Key]
		if !ok {
			if f.Required {
				return false
			}
			continue
		}
		delete(v, f.Key)
		switch f.Type {
		case "boolean":
			if _, ok := x.(bool); !ok {
				return false
			}
		case "string":
			s, ok := x.(string)
			if !ok || utf8.RuneCountInString(s) > f.MaxLength || len(f.Choices) > 0 && !slices.Contains(f.Choices, s) {
				return false
			}
		case "integer", "number":
			value, ok := x.(json.Number)
			if !ok {
				return false
			}
			if f.Type == "integer" {
				if _, err := value.Int64(); err != nil {
					return false
				}
			}
			n, err := value.Float64()
			if err != nil || !numeric(n, f.Type == "integer") || f.Minimum != nil && n < *f.Minimum || f.Maximum != nil && n > *f.Maximum {
				return false
			}
		}
	}
	return len(v) == 0
}

// ReportPolicy binds a single observation to its published schema. A property
// update is a scalar, not a replacement of unrelated required properties.
type ReportPolicy struct {
	FreshSeconds int64
	Licensed     bool
}

func Report(schema api.NodeSchema, kind, name string, raw json.RawMessage) (ReportPolicy, bool) {
	resolve := func(seconds int64, access string, valid bool) (ReportPolicy, bool) {
		if !valid || !policy(seconds, access) {
			return ReportPolicy{}, false
		}
		if seconds == 0 {
			seconds = 120
		}
		return ReportPolicy{FreshSeconds: seconds, Licensed: access == "licensed"}, true
	}
	if !json.Valid(raw) || !key.MatchString(name) {
		return ReportPolicy{}, false
	}
	switch kind {
	case "property":
		for _, f := range schema.Properties {
			if f.Key == name {
				f.Required = true
				value, err := json.Marshal(map[string]json.RawMessage{name: raw})
				return resolve(f.FreshSeconds, f.Access, err == nil && utf8.Valid(raw) && Values([]api.FieldSpec{f}, value))
			}
		}
	case "event":
		for _, e := range schema.Events {
			if e.Key == name {
				return resolve(e.FreshSeconds, e.Access, Values(e.Fields, raw))
			}
		}
	}
	return ReportPolicy{}, false
}
