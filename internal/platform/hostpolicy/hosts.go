// Package hostpolicy validates server-owned SSH machine classifications.
// Consumers apply them before authorization and again before actual effects.
package hostpolicy

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

var fingerprint = regexp.MustCompile(`^SHA256:[a-zA-Z0-9+/]{43}$`)
var unixUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,30}$`)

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
		if !validIdentity(v.Space, v.Fingerprint, v.User) {
			return nil, errors.New("invalid builder identity")
		}
	}
	return out, nil
}

func validIdentity(space, pin, user string) bool {
	return space != "" && fingerprint.MatchString(pin) && unixUser.MatchString(user) && user != "root"
}

// Host is server policy, never accepted as part of a project change.
// A fingerprint has one classification and one canonical root across spaces.
type Host struct {
	Space       string `json:"space"`
	Fingerprint string `json:"fingerprint"`
	User        string `json:"user"`
	Root        string `json:"root"`
	Stage       string `json:"stage"`
	Revision    int64  `json:"revision"`
	Probe       string `json:"probe"`
}

var managedPath = regexp.MustCompile(`^/[a-zA-Z0-9_-]+(?:/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)+$`)

func validHost(v Host) bool {
	return validIdentity(v.Space, v.Fingerprint, v.User) &&
		managedPath.MatchString(v.Root) && len(v.Root) <= 256 && slices.Contains([]string{"test", "production"}, v.Stage) && v.Revision > 0 &&
		(v.Probe == "" || (managedPath.MatchString(v.Probe) && v.Probe != v.Root && !strings.HasPrefix(v.Probe, v.Root+"/"))) &&
		(v.Stage != "production" || v.Probe != "")
}

// Only an explicitly registered test host in the builder's own space
// can run project scripts. A different SSH user is not a trust boundary.
func sharesBuilder(v Host, builder Builder) bool {
	return v.Fingerprint != builder.Fingerprint || v.Stage == "test" && v.Space == builder.Space
}

func Hosts(raw string, builders []Builder) ([]Host, error) {
	if raw == "" {
		return nil, nil
	}
	var hosts []Host
	invalid := errors.New("invalid deployment host policy")
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || d.Decode(&hosts) != nil || hosts == nil {
		return nil, invalid
	}
	for i, v := range hosts {
		if !validHost(v) {
			return nil, invalid
		}
		for _, other := range hosts[:i] {
			if v.Fingerprint == other.Fingerprint && (v.Space == other.Space || v.Stage != other.Stage || v.Root != other.Root || v.Probe != other.Probe || v.Revision != other.Revision || v.User != other.User) {
				return nil, invalid
			}
		}
		for _, builder := range builders {
			if !sharesBuilder(v, builder) {
				return nil, invalid
			}
		}
	}
	return hosts, nil
}

// AllowsOperation checks all aliases across spaces. Unknown operations fail
// closed on production machines, including future command and lifecycle types.
func AllowsOperation(hosts []Host, fingerprint, kind string) bool {
	for _, h := range hosts {
		if h.Stage == "production" && h.Fingerprint == fingerprint {
			return kind == "read"
		}
	}
	return true
}
