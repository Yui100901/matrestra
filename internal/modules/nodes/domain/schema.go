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

func fields(specs []api.FieldSpec) bool {
	if len(specs) > 100 {
		return false
	}
	used := map[string]bool{}
	for _, f := range specs {
		if !key.MatchString(f.Key) || used[f.Key] || f.Unit != "" && (!Name(f.Unit) || len(f.Unit) > 32) {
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
		if !key.MatchString(e.Key) || events[e.Key] || e.Fields == nil || !fields(e.Fields) {
			return false
		}
		events[e.Key] = true
	}
	for _, a := range schema.Actions {
		if !key.MatchString(a.Key) || actions[a.Key] || !slices.Contains([]string{"normal", "high"}, a.Risk) ||
			!slices.Contains([]string{"free", "licensed"}, a.Access) || a.Inputs == nil || a.Outputs == nil || !fields(a.Inputs) || !fields(a.Outputs) {
			return false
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
