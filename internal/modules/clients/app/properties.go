package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/events/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/control"
)

// The flow-only build leaves both adapters absent.
type Observations struct {
	Latest  func(context.Context, *sql.Tx, string, api.Node, string, string, int64) (*api.Reading, error)
	Journal interface {
		Tail(context.Context, *sql.Tx, string, []contract.Topic) (int64, error)
		Next(context.Context, *sql.Tx, string, []contract.Topic, int64) (*api.DeviceEvent, error)
	}
}

func (s *Service) Properties(ctx context.Context, bearer, instance string) (control.Properties, error) {
	out := control.Properties{InstanceID: instance, Properties: []control.Property{}}
	err := s.readScope(ctx, bearer, func(tx *sql.Tx, v Access) error {
		if s.Latest == nil || v.Scope.InstanceID != instance || len(v.Scope.Properties) == 0 {
			return access.ErrDenied
		}
		if err := s.Bus.Require(ctx, tx, "telemetry"); err != nil {
			return exposed(err)
		}
		now := s.Bus.Now().UnixMilli()
		for _, source := range v.Exposure.Sources {
			if source.Subscribe {
				continue
			}
			sample, err := s.Latest(ctx, tx, v.Client.Space, source.Node, "property", strings.TrimPrefix(source.Name, "property."), now)
			if err != nil {
				return err
			}
			p := control.Property{Role: source.Role, Index: source.Index, Field: source.Name, Quality: "missing", Stale: true}
			if sample != nil {
				p.Quality, p.SampledAt, p.Stale = sample.Quality, sample.SampledAt, sample.Stale
				p.Value = json.RawMessage(sample.ValueJSON)
			}
			out.Properties = append(out.Properties, p)
		}
		return nil
	})
	if err != nil {
		return control.Properties{}, err
	}
	return out, nil
}
