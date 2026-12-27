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

func (s *Service) environment(ctx context.Context, tx *sql.Tx, a access.Subject, machine api.ProjectUse) (environment, error) {
	if s.Variables == nil {
		return environment{}, nil
	}
	settings, err := s.Variables(ctx, tx, a, api.SettingScope{ProjectID: machine.ProjectID, Environment: machine.Environment})
	if err != nil || len(settings) == 0 {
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
