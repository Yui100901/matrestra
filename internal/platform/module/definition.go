// Package module defines the build-time contract. Availability and access are
// separate decisions made at invocation time.
package module

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Yui100901/matrestra/api"
	"io"
	"regexp"
	"slices"
	"strings"
)

type Definition struct {
	Permissions []api.Permission `json:"permissions,omitempty"`
	ID          string           `json:"id"`
	Entries     []Entry          `json:"entries,omitempty"`
	Requires    []string         `json:"requires"`
	Optional    []string         `json:"optional"`
	Provides    []string         `json:"provides"`
	Tables      []string         `json:"tables"`
	Ports       []string         `json:"ports,omitempty"`
	Settings    []string         `json:"settings,omitempty"`
}

var identifier = regexp.MustCompile("^[a-z][a-z0-9_]*$")

func Parse(raw []byte) (Definition, error) {
	var def Definition
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&def); err != nil {
		return def, err
	}
	if dec.Decode(new(any)) != io.EOF {
		return def, errors.New("trailing module metadata")
	}
	if !identifier.MatchString(def.ID) || len(def.Provides) == 0 {
		return def, errors.New("invalid module ID or empty capabilities")
	}
	for _, list := range [][]string{append(slices.Clone(def.Requires), def.Optional...), def.Tables, def.Provides} {
		seen := map[string]bool{}
		for _, id := range list {
			if !identifier.MatchString(id) || seen[id] {
				return def, fmt.Errorf("%s: invalid or duplicate name %q", def.ID, id)
			}
			seen[id] = true
		}
	}
	bindings := map[string]bool{}
	for _, e := range def.Entries {
		key := e.Kind + "/" + e.Name
		if !slices.Contains([]string{"route", "menu", "listener", "timer", "queue", "subscription", "tool", "permission"}, e.Kind) || !identifier.MatchString(e.Name) || !strings.HasPrefix(e.Permission, def.ID+".") || !identifier.MatchString(strings.TrimPrefix(e.Permission, def.ID+".")) || bindings[key] {
			return def, fmt.Errorf("%s: invalid entry %s", def.ID, key)
		}
		bindings[key] = true
	}
	if slices.Contains(def.Optional, def.ID) {
		return def, errors.New("self dependency")
	}
	return def, validatePermissions(def)
}

// Resolve validates the complete selection before any provider runs. The
// optional list describes consumers and never installs a missing provider.
func Resolve(defs []Definition) ([]Definition, error) {
	byID := map[string]Definition{}
	tables := map[string]string{}
	ids := make([]string, 0, len(defs))
	for _, d := range defs {
		if _, ok := byID[d.ID]; ok || !identifier.MatchString(d.ID) {
			return nil, fmt.Errorf("invalid or duplicate module %q", d.ID)
		}
		for _, t := range d.Tables {
			if owner := tables[t]; owner != "" {
				return nil, fmt.Errorf("%s: table %s already owned by %s", d.ID, t, owner)
			}
			tables[t] = d.ID
		}
		byID[d.ID] = d
		ids = append(ids, d.ID)
	}
	slices.Sort(ids)
	var result []Definition
	visited := map[string]bool{}
	var visit func(string, []string) error
	visit = func(id string, chain []string) error {
		if visited[id] {
			return nil
		}
		path := append(chain, id)
		if slices.Contains(chain, id) {
			return fmt.Errorf("dependency cycle: %s", strings.Join(path, " -> "))
		}
		d, ok := byID[id]
		if !ok {
			return fmt.Errorf("missing provider: %s", strings.Join(path, " -> "))
		}
		for _, dep := range d.Requires {
			if err := visit(dep, path); err != nil {
				return err
			}
		}
		visited[id] = true
		result = append(result, d)
		return nil
	}
	for _, id := range ids {
		if err := visit(id, nil); err != nil {
			return nil, err
		}
	}
	return result, nil
}
