package app

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// Each optional module owns both its storage format and its visibility rules.
// Reference assignments alone are not evidence that an object uses the secret.
func (s *Service) consumers(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.VaultUsageQuery, history bool) (api.VaultUsage, error) {
	out := api.VaultUsage{Sources: []string{}, Current: []api.VaultConsumer{}, History: []api.VaultConsumer{}}
	if !target.MatchString(ref.ID) || ref.Revision < 1 {
		return out, access.ErrInvalid
	}
	v, err := get(ctx, tx, a.Space, ref.ID)
	if err != nil {
		return out, err
	}
	if v.Revision != ref.Revision {
		return out, access.ErrConflict
	}
	for _, key := range slices.Sorted(maps.Keys(s.Consumers)) {
		if s.Bus.Require(ctx, tx, key) != nil {
			continue
		}
		if err = s.Consumers[key](ctx, tx, a, v, history, &out); err != nil {
			return out, err
		}
	}
	slices.SortStableFunc(out.History, func(x, y api.VaultConsumer) int { return cmp.Compare(y.At, x.At) })
	return out, nil
}

func (s *Service) Usage(ctx context.Context, in api.VaultUsageQuery) (api.VaultUsage, error) {
	var out api.VaultUsage
	err := s.Run(ctx, "vault.usage", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		out, err = s.consumers(ctx, tx, a, in, true)
		return err
	})
	if err != nil {
		return api.VaultUsage{}, err
	}
	return out, nil
}

// Match the entire registered location, including revisions, before and after
// a module's own guarded check. No caller-chosen endpoint or credentials.
func (s *Service) VerifyConsumer(ctx context.Context, in api.VaultConsumerCheck) (api.VaultConsumerResult, error) {
	check := s.Checks[in.Location.Kind]
	if check == nil {
		return api.VaultConsumerResult{}, access.ErrDenied
	}
	var actor access.Subject
	guard := func(ctx context.Context, tx *sql.Tx, a access.Subject, event string) error {
		if a != actor || s.Check(ctx, tx, use) != nil {
			return access.ErrDenied
		}
		usage, err := s.consumers(ctx, tx, a, in.Credential, false)
		if err != nil {
			return err
		}
		for _, row := range usage.Current {
			if row.CanVerify && row.VaultLocation == in.Location {
				return s.Audit(ctx, tx, a, event, in.Credential.ID)
			}
		}
		return access.ErrDenied
	}
	err := s.Run(ctx, "vault.verify_consumer", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		actor = a
		return guard(ctx, tx, a, "vault.consumer_check_start")
	})
	if err != nil {
		return api.VaultConsumerResult{}, err
	}
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	status, err := check(probe, in.Location)
	cancel()
	if err != nil {
		status = "failed"
	}
	switch status {
	case "connected", "changed", "authentication_failed", "unreachable":
	default:
		status = "failed"
	}
	result := api.VaultConsumerResult{Status: status, CheckedAt: s.Bus.Now().UnixMilli()}
	err = s.Run(ctx, "vault.verify_consumer_result", manage, func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		return guard(ctx, tx, a, "vault.consumer_"+status)
	})
	if err != nil {
		return api.VaultConsumerResult{}, err
	}
	return result, nil
}
