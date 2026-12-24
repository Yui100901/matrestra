// Package domain contains the portable, versioned node capability rules.
package domain

import (
	"encoding/json"
	"slices"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	scalar "github.com/Yui100901/matrestra/internal/platform/fields"
)

func Name(name string) bool                          { return scalar.Name(name) }
func fields(specs []api.FieldSpec) bool              { return scalar.Specs(specs) }
func Values(specs []api.FieldSpec, data []byte) bool { return scalar.Values(specs, data) }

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
		if !scalar.Key(e.Key) || events[e.Key] || e.Fields == nil || !scalar.Policy(e.FreshSeconds, e.Access) || !scalar.Payload(e.Fields) {
			return false
		}
		events[e.Key] = true
	}
	for _, a := range schema.Actions {
		if a.RetrySafe && a.Risk != "normal" || !scalar.Key(a.Key) || actions[a.Key] || !slices.Contains([]string{"normal", "high"}, a.Risk) ||
			!slices.Contains([]string{"free", "licensed"}, a.Access) || a.Inputs == nil || a.Outputs == nil || !scalar.Payload(a.Inputs) || !scalar.Payload(a.Outputs) {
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

// ReportPolicy binds a single observation to its published schema. A property
// update is a scalar, not a replacement of unrelated required properties.
type ReportPolicy struct {
	FreshSeconds int64
	Licensed     bool
}

func Report(schema api.NodeSchema, kind, name string, raw json.RawMessage) (ReportPolicy, bool) {
	resolve := func(seconds int64, access string, valid bool) (ReportPolicy, bool) {
		if !valid || !scalar.Policy(seconds, access) {
			return ReportPolicy{}, false
		}
		if seconds == 0 {
			seconds = 120
		}
		return ReportPolicy{FreshSeconds: seconds, Licensed: access == "licensed"}, true
	}
	if !json.Valid(raw) || !scalar.Key(name) {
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
