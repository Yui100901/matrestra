package device

import (
	"encoding/json"
	"regexp"
)

// Observation is the body of a property or event operation. ID is stable
// across attempts and channels. The envelope carries a new ID on each send.
// Sequence increases per (session generation, operation, key).
type Observation struct {
	ID        string          `json:"id"`
	Key       string          `json:"key"`
	Sequence  int64           `json:"sequence"`
	SampledAt int64           `json:"sampledAt"`
	Quality   string          `json:"quality"`
	History   bool            `json:"history,omitempty"`
	Retained  bool            `json:"retained,omitempty"`
	Value     json.RawMessage `json:"value"`
	Binding   *Binding        `json:"binding,omitempty"`
}

var observationKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

func (v Observation) Valid() bool {
	if !identifier.MatchString(v.ID) || !observationKey.MatchString(v.Key) ||
		v.Sequence < 1 || v.Sequence > 9007199254740991 || v.SampledAt <= 0 || v.SampledAt > 9007199254740991 ||
		(v.Quality != "good" && v.Quality != "uncertain" && v.Quality != "bad") || !json.Valid(v.Value) {
		return false
	}
	return v.Binding == nil || identifier.MatchString(v.Binding.BindingID) && v.Binding.BindingGeneration > 0 &&
		identifier.MatchString(v.Binding.InstallationID) && identifier.MatchString(v.Binding.ReleaseID)
}

// Stored is a business receipt. Observations kept solely as history never
// act as a confirmation or a new automation input.
type Stored struct {
	ID          string `json:"id"`
	RecordID    string `json:"recordId"`
	Disposition string `json:"disposition"`
	Duplicate   bool   `json:"duplicate"`
}

func (r Stored) Valid(kind, id string) bool {
	return identifier.MatchString(r.RecordID) && identifier.MatchString(id) && r.ID == id &&
		(kind == "property" && (r.Disposition == "current" || r.Disposition == "history") ||
			kind == "event" && (r.Disposition == "event" || r.Disposition == "history"))
}
