package app

import (
	"context"
	"database/sql"
	"encoding/json"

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
	values map[string]string
	stamp  variableStamp
}

// Only opaque references travel with a deployment. Resolve each pin at the
// same authorization boundary as the machine settings, including on stage.
type variablePin struct {
	Name string
	Ref  api.SettingRef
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

func (s *Service) environment(ctx context.Context, tx *sql.Tx, a access.Subject, machine api.ProjectUse, pins ...variablePin) (environment, error) {
	if len(pins) > 0 && (s.Variables == nil || s.ResolveSetting == nil) {
		return environment{}, access.ErrDenied
	}
	if s.Variables == nil {
		return environment{}, nil
	}
	settings, err := s.Variables(ctx, tx, a, api.SettingScope{ProjectID: machine.ProjectID, Environment: machine.Environment})
	if err != nil {
		return environment{}, err
	}
	values := make(map[string]string, len(settings))
	refs := make([]api.SettingRef, 0, len(settings))
	for _, v := range settings {
		if _, exists := values[v.Name]; exists {
			return environment{}, access.ErrConflict
		}
		values[v.Name] = v.Value
		refs = append(refs, v.SettingRef)
	}
	// A selected, same-name variable from this project's named set wins
	// over the machine layers. A renamed port or a plain setting is only
	// an entry parameter and never creates an arbitrary environment key.
	seen := make(map[string]bool, len(pins))
	for _, pin := range pins {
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
	}
	if len(values) == 0 {
		return environment{}, nil
	}
	body, ok := domain.EnvironmentFile(values)
	if !ok {
		return environment{}, access.ErrInvalid
	}
	raw, err := json.Marshal(refs)
	if err != nil {
		return environment{}, err
	}
	return environment{values: values, stamp: variableStamp{
		Revisions: domain.EnvironmentDigest(raw),
		Content:   domain.EnvironmentDigest([]byte(body)),
		Size:      int64(len(body)),
	}}, nil
}
