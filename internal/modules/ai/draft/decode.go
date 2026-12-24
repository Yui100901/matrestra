package draft

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/sanitize"
)

var ErrInvalid = errors.New("invalid draft")
var keyName = regexp.MustCompile(`^(nodes|edges|id|type|version|label|x|y|sources|parameters|inputs|outputs|repeat|continue|name|kind|required|from|port|to|when)$`)
var ident = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]{0,31}$`)

// Reject duplicate and case-aliased keys before decoding. Constants, default
// values, overrides, and any executable envelope are outside this subset.
func value(d *json.Decoder, depth int) error {
	if depth > 8 {
		return ErrInvalid
	}
	token, err := d.Token()
	if err != nil || token == nil {
		return ErrInvalid
	}
	switch t := token.(type) {
	case string:
		if len(t) > 256 || sanitize.Redact(t) != t {
			return ErrInvalid
		}
	case json.Delim:
		end := json.Delim(']')
		if t == '{' {
			end = '}'
		} else if t != '[' {
			return ErrInvalid
		}
		seen := map[string]bool{}
		for d.More() {
			if t == '{' {
				k, err := d.Token()
				key, ok := k.(string)
				if err != nil || !ok || !keyName.MatchString(key) || seen[key] {
					return ErrInvalid
				}
				seen[key] = true
			}
			if value(d, depth+1) != nil {
				return ErrInvalid
			}
		}
		if k, err := d.Token(); err != nil || k != end {
			return ErrInvalid
		}
	}
	return nil
}

func Parse(raw string) (api.GraphDraft, error) {
	var draft api.GraphDraft
	if len(raw) > 65536 || !utf8.ValidString(raw) {
		return draft, ErrInvalid
	}
	d := json.NewDecoder(strings.NewReader(raw))
	if value(d, 0) != nil {
		return draft, ErrInvalid
	}
	if _, err := d.Token(); err != io.EOF {
		return draft, ErrInvalid
	}
	d = json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&draft) != nil || len(draft.Nodes) == 0 || len(draft.Nodes) > 24 || len(draft.Edges) > 48 || draft.Edges == nil {
		return api.GraphDraft{}, ErrInvalid
	}
	for _, n := range draft.Nodes {
		if !ident.MatchString(n.ID) || len(n.Parameters) > 10 || len(n.Inputs) > 10 || len(n.Outputs) > 0 || n.Repeat != 0 || n.Continue {
			return api.GraphDraft{}, ErrInvalid
		}
		switch n.Type {
		case "engine.start", "engine.end", "engine.wait", "engine.parallel", "engine.join", "delivery.shell", "delivery.deploy":
		default:
			return api.GraphDraft{}, ErrInvalid
		}
		for _, in := range n.Inputs {
			if !ident.MatchString(in.Name) || !ident.MatchString(in.From) || !ident.MatchString(in.Port) {
				return api.GraphDraft{}, ErrInvalid
			}
		}
		for _, p := range n.Parameters {
			if !ident.MatchString(p.Name) || !ident.MatchString(p.Kind) {
				return api.GraphDraft{}, ErrInvalid
			}
		}
	}
	for _, e := range draft.Edges {
		if !ident.MatchString(e.From) || !ident.MatchString(e.To) || e.When != "" {
			return api.GraphDraft{}, ErrInvalid
		}
	}
	return draft, nil
}
