package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Only these fingerprints belong in a durable plan. The actual values
// are resolved again under the current authorization before transfer.
type variableStamp struct {
	Revisions string
	Content   string
	Size      int64
}

type environment struct {
	values  map[string]string
	stamp   variableStamp
	layers  []api.GraphEnvironmentLayer
	private bool
}

// Only opaque references travel with a deployment. Resolve each pin at the
// same authorization boundary as the machine settings, including on stage.
type variablePin struct {
	Name  string
	Ref   api.SettingRef
	Layer api.GraphEnvironmentSource `json:",omitzero"`
}

func pinnedVariables(ports []api.GraphPort) []variablePin {
	var pins []variablePin
	for _, p := range ports {
		if p.Setting != nil {
			pins = append(pins, variablePin{Name: p.Name, Ref: *p.Setting})
		}
	}
	return pins
}

func graphVariables(ports []api.GraphPort, sources []api.GraphEnvironmentSource) []variablePin {
	pins := pinnedVariables(ports)
	for _, v := range sources {
		pins = append(pins, variablePin{Layer: v})
	}
	return pins
}

func (s *Service) environment(ctx context.Context, tx *sql.Tx, a access.Subject, machine api.ProjectUse, pins ...variablePin) (environment, error) {
	return s.resolveEnvironment(ctx, tx, a, machine, true, pins...)
}

// Only an editor preview may omit the target layer. Actual execution must
// retain the machine validation performed by the project variable adapter.
func (s *Service) resolveEnvironment(ctx context.Context, tx *sql.Tx, a access.Subject, machine api.ProjectUse, target bool, pins ...variablePin) (environment, error) {
	if len(pins) > 0 && s.Variables == nil {
		return environment{}, access.ErrDenied
	}
	if s.Variables == nil {
		return environment{}, nil
	}
	var settings []api.Setting
	if target {
		var err error
		settings, err = s.Variables(ctx, tx, a, api.SettingScope{ProjectID: machine.ProjectID, Environment: machine.Environment})
		if err != nil {
			return environment{}, err
		}
	}
	var env environment
	var sources []api.GraphEnvironmentSource
	base := api.GraphEnvironmentLayer{Kind: "target", Keys: []string{}}
	values := make(map[string]string, len(settings))
	refs := make([]api.SettingRef, 0, len(settings))
	for _, v := range settings {
		if _, exists := values[v.Name]; exists {
			return environment{}, access.ErrConflict
		}
		values[v.Name] = v.Value
		refs = append(refs, v.SettingRef)
		base.Keys = append(base.Keys, v.Name)
	}
	if target {
		slices.Sort(base.Keys)
		env.layers = append(env.layers, base)
	}
	for _, pin := range pins {
		if pin.Layer.Kind == "" {
			continue
		}
		layer := pin.Layer
		sources = append(sources, layer)
		if len(sources) > maxEnvironmentSources {
			return environment{}, access.ErrInvalid
		}
		next, err := s.layerValues(ctx, tx, a, machine.ProjectID, layer)
		if err != nil {
			return environment{}, err
		}
		env.private = env.private || layer.Kind == "file"
		keys := make([]string, 0, len(next))
		for key, value := range next {
			values[key] = value
			keys = append(keys, key)
		}
		slices.Sort(keys)
		env.layers = append(env.layers, api.GraphEnvironmentLayer{Kind: layer.Kind, Keys: keys})
	}
	// A selected, same-name variable from this project's named set wins
	// over the machine layers. A renamed port or a plain setting is only
	// an entry parameter and never creates an arbitrary environment key.
	fixed := api.GraphEnvironmentLayer{Kind: "pinned"}
	seen := make(map[string]bool, len(pins))
	for _, pin := range pins {
		if pin.Layer.Kind != "" {
			continue
		}
		if s.ResolveSetting == nil {
			return environment{}, access.ErrDenied
		}
		v, err := s.ResolveSetting(ctx, tx, a, pin.Ref)
		if err != nil {
			return environment{}, err
		}
		if v.SettingRef != pin.Ref || seen[pin.Name] {
			return environment{}, access.ErrConflict
		}
		seen[pin.Name] = true
		if v.SetID == "" {
			continue
		}
		if v.ProjectID == "" || v.ProjectID != machine.ProjectID || v.Environment != "" {
			return environment{}, access.ErrDenied
		}
		if v.Name != pin.Name {
			continue
		}
		values[v.Name] = v.Value
		refs = append(refs, v.SettingRef)
		fixed.Keys = append(fixed.Keys, v.Name)
	}
	if len(fixed.Keys) > 0 {
		slices.Sort(fixed.Keys)
		env.layers = append(env.layers, fixed)
	}
	if len(values) == 0 && len(sources) == 0 {
		return env, nil
	}
	body, ok := domain.EnvironmentFile(values)
	if !ok {
		return environment{}, access.ErrInvalid
	}
	var revision any = refs
	if len(sources) > 0 {
		revision = struct {
			Refs   []api.SettingRef
			Layers []api.GraphEnvironmentSource
		}{refs, sources}
	}
	raw, err := json.Marshal(revision)
	if err != nil {
		return environment{}, err
	}
	env.values = values
	env.stamp = variableStamp{
		Revisions: domain.EnvironmentDigest(raw),
		Content:   domain.EnvironmentDigest([]byte(body)),
		Size:      int64(len(body)),
	}
	return env, nil
}
